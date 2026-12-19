package parsers

import (
	"context"
	"errors"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

// ErrNoNativeParser indicates a platform should fall through directly to yt-dlp.
var ErrNoNativeParser = errors.New("no native parser for platform")

// ErrNotFound indicates the target media was deleted or is private (decisive: do not waste fallback).
var ErrNotFound = errors.New("media not found or deleted")

// FetchRequest is a transport-agnostic HTTP request routed through NodeService.ProxyFetch.
type FetchRequest struct {
	URL             string
	Method          string
	Headers         map[string]string
	Body            []byte
	FollowRedirects bool
	TLSProfile      string // "chrome", "firefox", "safari", "safari_ios", "auto"
}

// FetchResponse is the raw upstream HTTP response returned by a regional node.
type FetchResponse struct {
	StatusCode int
	FinalURL   string
	Headers    map[string]string
	Body       []byte
}

// Fetcher executes HTTP requests via a regional node's TLS-fingerprinted proxy.
type Fetcher interface {
	Fetch(ctx context.Context, req FetchRequest) (*FetchResponse, error)
}

// ParsedAsset represents a single downloadable media asset before proxy signing.
type ParsedAsset struct {
	ID          string
	Label       string
	MimeType    string
	Extension   string
	SizeBytes   int64
	DirectURL   string
	Headers     map[string]string
	IsImage     bool
	IsHLS       bool
	PreferProxy bool
}

// ParsedPage represents a selectable part/episode in multi-part media (e.g. Bilibili P1..Pn).
type ParsedPage struct {
	Index           int32
	Title           string
	DurationSeconds int64
	URL             string
}

// ParsedMedia is the unified output of any native platform parser.
type ParsedMedia struct {
	Platform        string
	NormalizedURL   string
	Title           string
	Author          string
	CoverURL        string
	CoverHeaders    map[string]string
	DurationSeconds int64
	Kind            mediakitv1.MediaKind
	Assets          []ParsedAsset
	Pages           []ParsedPage
	ActivePage      int32
}

// Parse dispatches to the native Go parser for supported platforms.
func Parse(ctx context.Context, platformID, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	switch platformID {
	case "bilibili":
		return parseBilibili(ctx, rawURL, fetcher)
	case "douyin":
		return parseDouyin(ctx, rawURL, fetcher)
	case "xiaohongshu":
		return parseXiaohongshu(ctx, rawURL, fetcher)
	case "kuaishou":
		return parseKuaishou(ctx, rawURL, fetcher)
	case "x":
		return parseX(ctx, rawURL, fetcher)
	case "wechat":
		return parseWechat(ctx, rawURL, fetcher)
	case "weibo":
		return parseWeibo(ctx, rawURL, fetcher)
	case "telegram":
		return parseTelegram(ctx, rawURL, fetcher)
	case "threads":
		return parseThreads(ctx, rawURL, fetcher)
	default:
		return nil, ErrNoNativeParser
	}
}

// ParseRenderedHTML parses HTML obtained from a JS-rendering fallback (e.g., Cloudflare Kitesurf).
func ParseRenderedHTML(platformID, finalURL, html string) (*ParsedMedia, error) {
	switch platformID {
	case "xiaohongshu":
		return parseXiaohongshuHTML(finalURL, html)
	case "douyin":
		awemeID := extractDouyinID(finalURL)
		if awemeID != "" {
			return parseDouyinRouterData(awemeID, html)
		}
		return nil, errors.New("douyin: rendered html missing router data")
	case "kuaishou":
		return parseKuaishouHTML(finalURL, html)
	default:
		return nil, ErrNoNativeParser
	}
}
