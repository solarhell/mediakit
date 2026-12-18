package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"connectrpc.com/connect"
	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
	"github.com/solarhell/mediakit/backend/internal/platform"
	"github.com/solarhell/mediakit/backend/internal/token"
)

// RegionalNode binds a NodeServiceClient to a named region (e.g., "cn-residential", "overseas").
type RegionalNode struct {
	Name   string
	Region string
	Client mediakitv1connect.NodeServiceClient
	Token  string
}

// Config configures the public MediaService gateway.
type Config struct {
	Nodes        []RegionalNode
	LocalNode    mediakitv1connect.NodeServiceHandler // Optional in-process node for -mode=all
	ProxyBaseURL string                               // e.g. https://proxy.dl.example.com
	Signer       *token.Signer                        // Optional AES-256-GCM signer for Worker URLs
	Logger       *slog.Logger
}

// Service implements mediakitv1connect.MediaServiceHandler.
type Service struct {
	cfg    Config
	logger *slog.Logger
}

func NewService(cfg Config) *Service {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{cfg: cfg, logger: logger}
}

func (s *Service) Parse(
	ctx context.Context,
	req *connect.Request[mediakitv1.ParseRequest],
) (*connect.Response[mediakitv1.ParseResponse], error) {
	extractedURL, ok := platform.ExtractURL(req.Msg.GetRawInput())
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("no valid http(s) url found in input"))
	}

	spec := platform.Detect(extractedURL)
	dlpResp, resolvedBy, err := s.extractWithFallback(ctx, spec, extractedURL, req.Msg.GetPreferredQuality())
	if err != nil {
		return nil, err
	}

	title := strings.TrimSpace(dlpResp.GetTitle())
	if title == "" {
		title = spec.DisplayName + " media"
	}

	coverURL := dlpResp.GetThumbnailUrl()
	if coverURL != "" && s.cfg.Signer != nil && s.cfg.ProxyBaseURL != "" {
		if signedCover, err := s.cfg.Signer.BuildProxyURL(s.cfg.ProxyBaseURL, token.Payload{
			URL:  coverURL,
			Kind: token.KindImage,
		}); err == nil {
			coverURL = signedCover
		}
	}

	assets := s.buildAssets(spec, title, dlpResp.GetFormats())
	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO
	if len(assets) > 0 && strings.HasPrefix(assets[0].GetMimeType(), "audio/") {
		kind = mediakitv1.MediaKind_MEDIA_KIND_AUDIO
	}

	resp := connect.NewResponse(&mediakitv1.ParseResponse{
		Platform:        spec.ID,
		NormalizedUrl:   extractedURL,
		Title:           title,
		Author:          dlpResp.GetUploader(),
		CoverUrl:        coverURL,
		DurationSeconds: dlpResp.GetDurationSeconds(),
		Kind:            kind,
		Assets:          assets,
		ResolvedBy:      resolvedBy,
	})
	// Allow Cloudflare Free CDN to cache idempotent GET Parse responses.
	resp.Header().Set("Cache-Control", "public, s-maxage=600, stale-while-revalidate=3600")
	return resp, nil
}

func (s *Service) ListPlatforms(
	_ context.Context,
	_ *connect.Request[mediakitv1.ListPlatformsRequest],
) (*connect.Response[mediakitv1.ListPlatformsResponse], error) {
	resp := connect.NewResponse(&mediakitv1.ListPlatformsResponse{
		Platforms: platform.ListProto(),
	})
	resp.Header().Set("Cache-Control", "public, max-age=3600")
	return resp, nil
}

func (s *Service) extractWithFallback(
	ctx context.Context,
	spec platform.Spec,
	targetURL string,
	preferredQuality string,
) (*mediakitv1.ExtractDlpResponse, string, error) {
	candidates := s.orderNodesForRegion(spec.DefaultRegion)
	var lastErr error

	for _, n := range candidates {
		rpcReq := connect.NewRequest(&mediakitv1.ExtractDlpRequest{
			Url:              targetURL,
			PreferredQuality: preferredQuality,
		})
		if n.Token != "" {
			rpcReq.Header().Set("Authorization", "Bearer "+n.Token)
		}
		res, err := n.Client.ExtractDlp(ctx, rpcReq)
		if err == nil {
			return res.Msg, "yt_dlp:" + n.Name, nil
		}
		s.logger.Warn("remote node extract failed", "node", n.Name, "region", n.Region, "error", err)
		lastErr = err
	}

	if s.cfg.LocalNode != nil {
		res, err := s.cfg.LocalNode.ExtractDlp(ctx, connect.NewRequest(&mediakitv1.ExtractDlpRequest{
			Url:              targetURL,
			PreferredQuality: preferredQuality,
		}))
		if err == nil {
			return res.Msg, "yt_dlp:local", nil
		}
		lastErr = err
	}

	if lastErr == nil {
		return nil, "", connect.NewError(connect.CodeFailedPrecondition, errors.New("no media nodes configured"))
	}
	return nil, "", connect.NewError(connect.CodeUnavailable, fmt.Errorf("all resolvers failed: %w", lastErr))
}

func (s *Service) orderNodesForRegion(preferredRegion string) []RegionalNode {
	if len(s.cfg.Nodes) == 0 {
		return nil
	}
	ordered := make([]RegionalNode, len(s.cfg.Nodes))
	copy(ordered, s.cfg.Nodes)
	sort.SliceStable(ordered, func(i, j int) bool {
		iMatch := ordered[i].Region == preferredRegion
		jMatch := ordered[j].Region == preferredRegion
		return iMatch && !jMatch
	})
	return ordered
}

func (s *Service) buildAssets(spec platform.Spec, title string, formats []*mediakitv1.DlpFormat) []*mediakitv1.MediaAsset {
	// Prefer combined video+audio MP4 streams first (avoids HLS segment fan-out on CF Free),
	// then higher resolution, then audio-only tracks.
	sorted := make([]*mediakitv1.DlpFormat, len(formats))
	copy(sorted, formats)
	sort.SliceStable(sorted, func(i, j int) bool {
		return scoreFormat(sorted[i]) > scoreFormat(sorted[j])
	})

	const maxAssets = 8
	if len(sorted) > maxAssets {
		sorted = sorted[:maxAssets]
	}

	assets := make([]*mediakitv1.MediaAsset, 0, len(sorted))
	for _, f := range sorted {
		kind := token.KindStream
		if f.GetIsHls() {
			kind = token.KindHLS
		}
		ext := f.GetExt()
		if ext == "" {
			ext = "mp4"
		}
		filename := sanitizeFilename(title) + "." + ext

		var proxyURL string
		if s.cfg.Signer != nil && s.cfg.ProxyBaseURL != "" {
			if signed, err := s.cfg.Signer.BuildProxyURL(s.cfg.ProxyBaseURL, token.Payload{
				URL:      f.GetUrl(),
				Headers:  f.GetHttpHeaders(),
				Filename: filename,
				Kind:     kind,
			}); err == nil {
				proxyURL = signed
			}
		}

		assets = append(assets, &mediakitv1.MediaAsset{
			Id:          f.GetFormatId(),
			Label:       f.GetLabel(),
			MimeType:    f.GetMimeType(),
			Extension:   ext,
			SizeBytes:   f.GetFilesize(),
			DirectUrl:   f.GetUrl(),
			ProxyUrl:    proxyURL,
			PreferProxy: spec.PreferProxy || f.GetIsHls(),
		})
	}
	return assets
}

func scoreFormat(f *mediakitv1.DlpFormat) int {
	score := int(f.GetHeight())
	if f.GetHasVideo() && f.GetHasAudio() {
		score += 10000
	}
	if !f.GetIsHls() {
		score += 5000
	}
	if strings.EqualFold(f.GetExt(), "mp4") {
		score += 1000
	}
	return score
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "", "\"", "", "<", "", ">", "", "|", "")
	clean := strings.TrimSpace(replacer.Replace(name))
	if clean == "" {
		return "media"
	}
	runes := []rune(clean)
	if len(runes) > 48 {
		return string(runes[:48])
	}
	return clean
}
