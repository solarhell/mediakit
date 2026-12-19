package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
	"github.com/solarhell/mediakit/backend/internal/browserhttp"
	"github.com/solarhell/mediakit/backend/internal/traceid"
)

const (
	defaultFetchTimeout  = 15 * time.Second
	defaultDlpTimeout    = 30 * time.Second
	defaultRenderTimeout = 20 * time.Second
	maxProxyBodyBytes    = 8 << 20 // 8 MiB cap on ProxyFetch responses
)

// Config configures a regional MediaKit node.
type Config struct {
	NodeID               string
	Region               string
	YtdlpBin             string
	YtdlpProxy           string // Optional socks5/http proxy (e.g. mihomo on hk node)
	MaxDlpConcurrency    int
	CFAccountID          string // Cloudflare account ID for Browser Run (browser=kitesurf)
	CFAPIToken           string // Cloudflare API token with Browser Rendering permission
	SelfHostedKitesurf   string // Optional self-hosted Kitesurf endpoint (fallback on CF 429)
	Logger               *slog.Logger
}

// Service implements mediakitv1connect.NodeServiceHandler.
type Service struct {
	cfg        Config
	httpClient *http.Client
	browser    *browserhttp.Client
	dlpSem     chan struct{}
	logger     *slog.Logger

	kitesurfMu          sync.Mutex
	kitesurfNextAllowed time.Time
	kitesurfQuotaUntil  time.Time
}

// HasKitesurf reports whether this node has Cloudflare or self-hosted Kitesurf configured.
func (s *Service) HasKitesurf() bool {
	if s == nil {
		return false
	}
	return (s.cfg.CFAccountID != "" && s.cfg.CFAPIToken != "") || s.cfg.SelfHostedKitesurf != ""
}

func NewService(cfg Config) *Service {
	if cfg.NodeID == "" {
		cfg.NodeID = "local-node"
	}
	if cfg.Region == "" {
		cfg.Region = "default"
	}
	if cfg.YtdlpBin == "" {
		cfg.YtdlpBin = "yt-dlp"
	}
	if cfg.MaxDlpConcurrency <= 0 {
		cfg.MaxDlpConcurrency = 4
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.YtdlpProxy != "" {
		if proxyURL, err := url.Parse(cfg.YtdlpProxy); err == nil {
			transport.Proxy = http.ProxyURL(proxyURL)
		}
	}

	return &Service{
		cfg:        cfg,
		httpClient: &http.Client{Transport: transport},
		browser:    browserhttp.NewClient(),
		dlpSem:     make(chan struct{}, cfg.MaxDlpConcurrency),
		logger:     logger,
	}
}

func (s *Service) ProxyFetch(
	ctx context.Context,
	req *connect.Request[mediakitv1.ProxyFetchRequest],
) (*connect.Response[mediakitv1.ProxyFetchResponse], error) {
	msg := req.Msg
	if strings.TrimSpace(msg.GetUrl()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("url is required"))
	}

	timeout := defaultFetchTimeout
	if msg.GetTimeoutMs() > 0 {
		timeout = time.Duration(msg.GetTimeoutMs()) * time.Millisecond
	}

	resp, err := s.browser.Do(ctx, browserhttp.Request{
		URL:             msg.GetUrl(),
		Method:          msg.GetMethod(),
		Headers:         msg.GetHeaders(),
		Body:            msg.GetBody(),
		Timeout:         timeout,
		FollowRedirects: msg.GetFollowRedirects(),
		Profile:         msg.GetTlsProfile(),
		ProxyURL:        s.cfg.YtdlpProxy,
		MaxBodyBytes:    maxProxyBodyBytes,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("upstream fetch failed: %w", err))
	}

	return connect.NewResponse(&mediakitv1.ProxyFetchResponse{
		StatusCode: int32(resp.StatusCode),
		FinalUrl:   resp.FinalURL,
		Headers:    resp.Headers,
		Body:       resp.Body,
	}), nil
}

type ytdlpPayload struct {
	Extractor string        `json:"extractor"`
	Title     string        `json:"title"`
	Uploader  string        `json:"uploader"`
	Thumbnail string        `json:"thumbnail"`
	Duration  float64       `json:"duration"`
	URL       string        `json:"url"`
	Ext       string        `json:"ext"`
	Formats   []ytdlpFormat `json:"formats"`
}

type ytdlpFormat struct {
	FormatID    string            `json:"format_id"`
	FormatNote  string            `json:"format_note"`
	URL         string            `json:"url"`
	Ext         string            `json:"ext"`
	Protocol    string            `json:"protocol"`
	Height      int32             `json:"height"`
	Filesize    int64             `json:"filesize"`
	FilesizeApr int64             `json:"filesize_approx"`
	VCodec      string            `json:"vcodec"`
	ACodec      string            `json:"acodec"`
	HTTPHeaders map[string]string `json:"http_headers"`
}

func (s *Service) ExtractDlp(
	ctx context.Context,
	req *connect.Request[mediakitv1.ExtractDlpRequest],
) (*connect.Response[mediakitv1.ExtractDlpResponse], error) {
	targetURL := strings.TrimSpace(req.Msg.GetUrl())
	if targetURL == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("url is required"))
	}
	if _, err := exec.LookPath(s.cfg.YtdlpBin); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("yt-dlp binary not found: %w", err))
	}

	select {
	case s.dlpSem <- struct{}{}:
		defer func() { <-s.dlpSem }()
	case <-ctx.Done():
		return nil, connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
	}

	timeout := defaultDlpTimeout
	if req.Msg.GetTimeoutMs() > 0 {
		timeout = time.Duration(req.Msg.GetTimeoutMs()) * time.Millisecond
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"--dump-single-json", "--no-warnings", "--no-playlist", "--no-check-certificates"}
	if s.cfg.YtdlpProxy != "" {
		args = append(args, "--proxy", s.cfg.YtdlpProxy)
	}
	args = append(args, targetURL)

	cmd := exec.CommandContext(runCtx, s.cfg.YtdlpBin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("yt-dlp failed: %s", errMsg))
	}

	var parsed ytdlpPayload
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode yt-dlp json: %w", err))
	}

	out := &mediakitv1.ExtractDlpResponse{
		Extractor:       parsed.Extractor,
		Title:           parsed.Title,
		Uploader:        parsed.Uploader,
		ThumbnailUrl:    parsed.Thumbnail,
		DurationSeconds: int64(parsed.Duration),
	}

	for _, f := range parsed.Formats {
		if f.URL == "" {
			continue
		}
		hasVideo := f.VCodec != "" && f.VCodec != "none"
		hasAudio := f.ACodec != "" && f.ACodec != "none"
		if !hasVideo && !hasAudio {
			continue
		}
		isHLS := strings.Contains(strings.ToLower(f.Protocol), "m3u8") || strings.Contains(strings.ToLower(f.URL), ".m3u8")
		size := f.Filesize
		if size == 0 {
			size = f.FilesizeApr
		}
		label := f.FormatNote
		if label == "" && f.Height > 0 {
			label = fmt.Sprintf("%dp", f.Height)
		}
		if label == "" {
			if hasAudio && !hasVideo {
				label = "Audio"
			} else {
				label = f.FormatID
			}
		}

		out.Formats = append(out.Formats, &mediakitv1.DlpFormat{
			FormatId:    f.FormatID,
			Label:       label,
			Url:         f.URL,
			Ext:         f.Ext,
			MimeType:    inferMime(f.Ext, hasVideo, hasAudio, isHLS),
			Height:      f.Height,
			Filesize:    size,
			HasVideo:    hasVideo,
			HasAudio:    hasAudio,
			IsHls:       isHLS,
			HttpHeaders: f.HTTPHeaders,
		})
	}

	if len(out.Formats) == 0 && parsed.URL != "" {
		out.Formats = append(out.Formats, &mediakitv1.DlpFormat{
			FormatId: "default",
			Label:    "Default",
			Url:      parsed.URL,
			Ext:      parsed.Ext,
			MimeType: inferMime(parsed.Ext, true, true, strings.Contains(parsed.URL, ".m3u8")),
			HasVideo: true,
			HasAudio: true,
		})
	}

	return connect.NewResponse(out), nil
}

// RenderPage calls Cloudflare Browser Run (browser=kitesurf) first; on 429 or missing CF config,
// falls back to a self-hosted Kitesurf endpoint if configured.
func (s *Service) RenderPage(
	ctx context.Context,
	req *connect.Request[mediakitv1.RenderPageRequest],
) (*connect.Response[mediakitv1.RenderPageResponse], error) {
	targetURL := strings.TrimSpace(req.Msg.GetUrl())
	if targetURL == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("url is required"))
	}

	timeout := defaultRenderTimeout
	if req.Msg.GetTimeoutMs() > 0 {
		timeout = time.Duration(req.Msg.GetTimeoutMs()) * time.Millisecond
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 1. Try Cloudflare Browser Run with browser=kitesurf (free tier: 10 min/day).
	if s.cfg.CFAccountID != "" && s.cfg.CFAPIToken != "" {
		html, status, err := s.renderViaCloudflareKitesurf(runCtx, targetURL)
		if err == nil {
			return connect.NewResponse(&mediakitv1.RenderPageResponse{
				StatusCode: int32(status),
				FinalUrl:   targetURL,
				Html:       html,
				RenderedBy: "kitesurf:cf",
			}), nil
		}
		traceid.Logger(ctx, s.logger).Warn("cloudflare kitesurf render failed, checking self-hosted fallback", "error", err)
	}

	// 2. Fallback to self-hosted open-source Kitesurf (e.g. on lab 9950X LXC).
	if s.cfg.SelfHostedKitesurf != "" {
		html, status, err := s.renderViaSelfHosted(runCtx, targetURL)
		if err == nil {
			return connect.NewResponse(&mediakitv1.RenderPageResponse{
				StatusCode: int32(status),
				FinalUrl:   targetURL,
				Html:       html,
				RenderedBy: "kitesurf:self_hosted",
			}), nil
		}
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("self-hosted kitesurf failed: %w", err))
	}

	return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no kitesurf renderer configured"))
}

func (s *Service) renderViaCloudflareKitesurf(ctx context.Context, targetURL string) (string, int, error) {
	if err := s.acquireKitesurfSlot(); err != nil {
		return "", http.StatusTooManyRequests, err
	}

	endpoint := fmt.Sprintf(
		"https://api.cloudflare.com/client/v4/accounts/%s/browser-rendering/content?browser=kitesurf",
		url.PathEscape(s.cfg.CFAccountID),
	)
	body := map[string]any{
		"url":                 targetURL,
		"bestAttempt":         true,
		"rejectResourceTypes": []string{"image", "media", "font", "stylesheet"},
		"gotoOptions": map[string]any{
			"timeout": 15000,
		},
	}
	lower := strings.ToLower(targetURL)
	if strings.Contains(lower, "xiaohongshu.com") || strings.Contains(lower, "xhslink.") ||
		strings.Contains(lower, "douyin.com") || strings.Contains(lower, "kuaishou.com") {
		body["userAgent"] = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	}

	payload, _ := json.Marshal(body)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", 0, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+s.cfg.CFAPIToken)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxProxyBodyBytes))
	if err != nil {
		return "", resp.StatusCode, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		s.noteKitesurfQuotaExhausted()
		return "", resp.StatusCode, errors.New("cloudflare kitesurf quota/rate limit exceeded (429)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", resp.StatusCode, fmt.Errorf("cloudflare kitesurf status %d: %s", resp.StatusCode, string(raw))
	}

	var envelope struct {
		Success bool   `json:"success"`
		Result  string `json:"result"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && envelope.Result != "" {
		return envelope.Result, resp.StatusCode, nil
	}
	return string(raw), resp.StatusCode, nil
}

// acquireKitesurfSlot respects Cloudflare Free Browser Run limits (1 req / 10s, 10 min/day).
func (s *Service) acquireKitesurfSlot() error {
	now := time.Now()
	s.kitesurfMu.Lock()
	defer s.kitesurfMu.Unlock()
	if now.Before(s.kitesurfQuotaUntil) {
		return errors.New("cloudflare kitesurf in 429 cooldown")
	}
	if now.Before(s.kitesurfNextAllowed) {
		return errors.New("cloudflare kitesurf free-tier 10s rate cooldown active")
	}
	s.kitesurfNextAllowed = now.Add(10 * time.Second)
	return nil
}

func (s *Service) noteKitesurfQuotaExhausted() {
	s.kitesurfMu.Lock()
	s.kitesurfQuotaUntil = time.Now().Add(10 * time.Minute)
	s.kitesurfMu.Unlock()
}

func (s *Service) renderViaSelfHosted(ctx context.Context, targetURL string) (string, int, error) {
	payload, _ := json.Marshal(map[string]any{"url": targetURL})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.SelfHostedKitesurf, bytes.NewReader(payload))
	if err != nil {
		return "", 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxProxyBodyBytes))
	if err != nil {
		return "", resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", resp.StatusCode, fmt.Errorf("status %d", resp.StatusCode)
	}
	return string(raw), resp.StatusCode, nil
}

func (s *Service) Health(
	_ context.Context,
	_ *connect.Request[mediakitv1.HealthRequest],
) (*connect.Response[mediakitv1.HealthResponse], error) {
	_, dlpErr := exec.LookPath(s.cfg.YtdlpBin)
	kitesurfReady := (s.cfg.CFAccountID != "" && s.cfg.CFAPIToken != "") || s.cfg.SelfHostedKitesurf != ""
	return connect.NewResponse(&mediakitv1.HealthResponse{
		NodeId:            s.cfg.NodeID,
		Region:            s.cfg.Region,
		DlpAvailable:      dlpErr == nil,
		KitesurfAvailable: kitesurfReady,
	}), nil
}

func inferMime(ext string, hasVideo, hasAudio, isHLS bool) string {
	if isHLS {
		return "application/vnd.apple.mpegurl"
	}
	switch strings.ToLower(ext) {
	case "mp4", "m4v":
		return "video/mp4"
	case "webm":
		if !hasVideo && hasAudio {
			return "audio/webm"
		}
		return "video/webm"
	case "m4a":
		return "audio/mp4"
	case "mp3":
		return "audio/mpeg"
	case "ogg", "opus":
		return "audio/ogg"
	default:
		if !hasVideo && hasAudio {
			return "audio/mpeg"
		}
		return "video/mp4"
	}
}
