package browserhttp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	tlsclient "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
)

// Profile bundles a bogdanfinn/tls-client ClientProfile with a matching User-Agent.
type Profile struct {
	Name      string
	TLS       profiles.ClientProfile
	UserAgent string
}

var (
	ChromeProfile = Profile{
		Name:      "chrome",
		TLS:       profiles.Chrome_154,
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
	}
	FirefoxProfile = Profile{
		Name:      "firefox",
		TLS:       profiles.Firefox_148,
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:138.0) Gecko/20100101 Firefox/138.0",
	}
	SafariProfile = Profile{
		Name:      "safari",
		TLS:       profiles.Safari_27_2,
		UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.4 Safari/605.1.15",
	}
	SafariIOSProfile = Profile{
		Name:      "safari_ios",
		TLS:       profiles.Safari_IOS_16_0,
		UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 16_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/16.6 Mobile/15E148 Safari/604.1",
	}
	defaultRotation = []Profile{ChromeProfile, FirefoxProfile, SafariProfile}
)

// Request describes an impersonated HTTP fetch.
type Request struct {
	URL             string
	Method          string
	Headers         map[string]string
	Body            []byte
	Timeout         time.Duration
	FollowRedirects bool
	Profile         string // "auto", "chrome", "firefox", "safari", "safari_ios"
	ProxyURL        string // optional http/socks5 proxy URL
	MaxBodyBytes    int64
}

// Response captures the upstream HTTP status, final URL, headers, and body.
type Response struct {
	StatusCode int
	FinalURL   string
	Headers    map[string]string
	Body       []byte
	Profile    string
}

// Client performs TLS-fingerprinted HTTP requests using short-lived tls-client instances.
type Client struct {
	rotator atomic.Uint64
}

func NewClient() *Client {
	return &Client{}
}

// ResolveProfile maps a profile name to a concrete Profile (rotating on "auto" or "").
func (c *Client) ResolveProfile(name string) Profile {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "chrome":
		return ChromeProfile
	case "firefox":
		return FirefoxProfile
	case "safari":
		return SafariProfile
	case "safari_ios", "ios":
		return SafariIOSProfile
	default:
		idx := c.rotator.Add(1) - 1
		return defaultRotation[idx%uint64(len(defaultRotation))]
	}
}

// Do executes the request. When Profile is empty/"auto" and the upstream returns 403,
// it retries once with the next browser profile in the rotation.
func (c *Client) Do(ctx context.Context, req Request) (*Response, error) {
	first := c.ResolveProfile(req.Profile)
	resp, err := c.doOnce(ctx, req, first)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusForbidden && (req.Profile == "" || strings.EqualFold(req.Profile, "auto")) {
		next := c.ResolveProfile("auto")
		if retryResp, retryErr := c.doOnce(ctx, req, next); retryErr == nil {
			return retryResp, nil
		}
	}
	return resp, nil
}

func (c *Client) doOnce(ctx context.Context, req Request, prof Profile) (*Response, error) {
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	timeoutSec := int(timeout.Seconds())
	if timeoutSec < 1 {
		timeoutSec = 1
	}

	opts := []tlsclient.HttpClientOption{
		tlsclient.WithTimeoutSeconds(timeoutSec),
		tlsclient.WithClientProfile(prof.TLS),
		tlsclient.WithDisableHttp3(),
	}
	if !req.FollowRedirects {
		opts = append(opts, tlsclient.WithNotFollowRedirects())
	}
	if strings.TrimSpace(req.ProxyURL) != "" {
		opts = append(opts, tlsclient.WithProxyUrl(req.ProxyURL))
	}

	httpClient, err := tlsclient.NewHttpClient(tlsclient.NewNoopLogger(), opts...)
	if err != nil {
		return nil, fmt.Errorf("create tls-client: %w", err)
	}
	defer httpClient.CloseIdleConnections()

	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	var bodyReader io.Reader
	if len(req.Body) > 0 {
		bodyReader = bytes.NewReader(req.Body)
	}

	freq, err := fhttp.NewRequestWithContext(ctx, method, req.URL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	hasUA := false
	for k, v := range req.Headers {
		// Skip Accept-Encoding unless explicitly required; tls-client does not auto-decompress arbitrary encodings.
		if strings.EqualFold(k, "Accept-Encoding") {
			continue
		}
		if strings.EqualFold(k, "User-Agent") {
			hasUA = true
		}
		freq.Header.Set(k, v)
	}
	if !hasUA {
		freq.Header.Set("User-Agent", prof.UserAgent)
	}
	if frequestHasNoHeader(freq.Header, "Accept") {
		freq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	}
	if frequestHasNoHeader(freq.Header, "Accept-Language") {
		freq.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	}

	fresp, err := httpClient.Do(freq)
	if err != nil {
		return nil, fmt.Errorf("tls-client fetch (%s): %w", prof.Name, err)
	}
	defer fresp.Body.Close()

	maxBytes := req.MaxBodyBytes
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	rawBody, err := io.ReadAll(io.LimitReader(fresp.Body, maxBytes))
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}

	outHeaders := make(map[string]string, len(fresp.Header))
	for k, vals := range fresp.Header {
		if len(vals) > 0 {
			outHeaders[k] = strings.Join(vals, ", ")
		}
	}

	finalURL := req.URL
	if fresp.Request != nil && fresp.Request.URL != nil {
		finalURL = fresp.Request.URL.String()
	}

	return &Response{
		StatusCode: fresp.StatusCode,
		FinalURL:   finalURL,
		Headers:    outHeaders,
		Body:       rawBody,
		Profile:    prof.Name,
	}, nil
}

func frequestHasNoHeader(h fhttp.Header, key string) bool {
	return strings.TrimSpace(h.Get(key)) == ""
}
