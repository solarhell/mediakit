package parsers

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

var (
	wechatOGTitleRe  = regexp.MustCompile(`(?i)<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`)
	wechatAuthorRe   = regexp.MustCompile(`(?i)var\s+nickname\s*=\s*htmlDecode\("([^"]+)"\)|<meta[^>]+name=["']author["'][^>]+content=["']([^"']+)["']`)
	wechatCoverRe    = regexp.MustCompile(`(?i)var\s+msg_cdn_url\s*=\s*"([^"]+)"|<meta[^>]+property=["']og:image["'][^>]+content=["']([^"']+)["']`)
	wechatDataSrcRe  = regexp.MustCompile(`(?i)(?:data-src|src)=["'](https?://mmbiz\.qpic\.cn/[^"'<> ]+)["']`)
	wechatVideoURLRe = regexp.MustCompile(`https?://mpvideo\.qpic\.cn/[^"'\\<> ]+\.mp4[^"'\\<> ]*`)
	wechatHeaders    = map[string]string{
		"Referer":    "https://mp.weixin.qq.com/",
		"Origin":     "https://mp.weixin.qq.com",
		"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
	}
)

func parseWechat(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	resp, err := fetcher.Fetch(ctx, FetchRequest{
		URL:             rawURL,
		Headers:         wechatHeaders,
		FollowRedirects: true,
		TLSProfile:      "chrome",
	})
	if err != nil {
		return nil, fmt.Errorf("wechat fetch article: %w", err)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("wechat article status %d", resp.StatusCode)
	}

	pageHTML := string(resp.Body)
	title := "WeChat Article"
	if m := wechatOGTitleRe.FindStringSubmatch(pageHTML); len(m) == 2 {
		title = strings.TrimSpace(html.UnescapeString(m[1]))
	}

	var author string
	if m := wechatAuthorRe.FindStringSubmatch(pageHTML); len(m) >= 2 {
		author = strings.TrimSpace(html.UnescapeString(firstNonEmpty(m[1], m[2])))
	}

	var cover string
	if m := wechatCoverRe.FindStringSubmatch(pageHTML); len(m) >= 2 {
		cover = upgradeHTTPS(strings.TrimSpace(html.UnescapeString(firstNonEmpty(m[1], m[2]))))
	}

	var assets []ParsedAsset
	seen := make(map[string]struct{})

	// 1. Extract any direct embedded mpvideo MP4 links.
	for i, raw := range wechatVideoURLRe.FindAllString(pageHTML, -1) {
		u := upgradeHTTPS(decodeWechatEscapes(raw))
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		assets = append(assets, ParsedAsset{
			ID:          fmt.Sprintf("video-%d", i),
			Label:       fmt.Sprintf("视频 %d", len(assets)+1),
			MimeType:    "video/mp4",
			Extension:   "mp4",
			DirectURL:   u,
			Headers:     wechatHeaders,
			PreferProxy: true,
		})
	}

	hasVideo := len(assets) > 0

	// 2. Extract article images (mmbiz.qpic.cn).
	imgIdx := 0
	for _, m := range wechatDataSrcRe.FindAllStringSubmatch(pageHTML, -1) {
		if len(m) < 2 {
			continue
		}
		u := upgradeHTTPS(html.UnescapeString(strings.TrimSpace(m[1])))
		if strings.Contains(u, "wx_fmt=svg") {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		if cover == "" {
			cover = u
		}
		ext, mime := inferWechatImageType(u)
		assets = append(assets, ParsedAsset{
			ID:          fmt.Sprintf("img-%d", imgIdx),
			Label:       fmt.Sprintf("图片 %d", imgIdx+1),
			MimeType:    mime,
			Extension:   ext,
			DirectURL:   u,
			Headers:     wechatHeaders,
			IsImage:     true,
			PreferProxy: true,
		})
		imgIdx++
		if imgIdx >= 30 {
			break
		}
	}

	if len(assets) == 0 {
		return nil, errors.New("wechat: no images or videos found in article")
	}

	kind := mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
	if hasVideo {
		kind = mediakitv1.MediaKind_MEDIA_KIND_VIDEO
	}

	return &ParsedMedia{
		Platform:      "wechat",
		NormalizedURL: resp.FinalURL,
		Title:         title,
		Author:        author,
		CoverURL:      cover,
		CoverHeaders:  wechatHeaders,
		Kind:          kind,
		Assets:        assets,
	}, nil
}

func decodeWechatEscapes(s string) string {
	s = strings.ReplaceAll(s, `\x26`, "&")
	s = strings.ReplaceAll(s, `\u0026`, "&")
	s = strings.ReplaceAll(s, `\/`, "/")
	return html.UnescapeString(s)
}

func inferWechatImageType(u string) (string, string) {
	lower := strings.ToLower(u)
	switch {
	case strings.Contains(lower, "wx_fmt=png"):
		return "png", "image/png"
	case strings.Contains(lower, "wx_fmt=gif"):
		return "gif", "image/gif"
	case strings.Contains(lower, "wx_fmt=webp"):
		return "webp", "image/webp"
	default:
		return "jpg", "image/jpeg"
	}
}
