package parsers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

var (
	weiboStatusIDRe  = regexp.MustCompile(`(?i)(?:weibo\.com/\d+/|m\.weibo\.cn/(?:detail|status)/|weibo\.cn/detail/)([0-9A-Za-z]+)`)
	weiboRenderData  = regexp.MustCompile(`(?s)\$render_data\s*=\s*\[\s*(\{.*?\})\s*\]\[0\]`)
	weiboDirectMP4Re = regexp.MustCompile(`https?://[^"'\\\s]+\.(?:mp4|mov)(?:\?[^"'\\\s]*)?`)
	weiboHeaders     = map[string]string{
		"Referer":    "https://m.weibo.cn/",
		"User-Agent": "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1",
	}
)

type weiboStatusPayload struct {
	OK   int             `json:"ok"`
	Data weiboStatusItem `json:"data"`
}

type weiboVisitorResp struct {
	Retcode int    `json:"retcode"`
	Msg     string `json:"msg"`
	Data    struct {
		Sub  string `json:"sub"`
		Subp string `json:"subp"`
	} `json:"data"`
}

type weiboStatusItem struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	RawText string `json:"raw_text"`
	User    struct {
		ScreenName string `json:"screen_name"`
	} `json:"user"`
	Pics []struct {
		URL   string `json:"url"`
		Large struct {
			URL string `json:"url"`
		} `json:"large"`
	} `json:"pics"`
	PageInfo *struct {
		Title   string `json:"title"`
		PagePic struct {
			URL string `json:"url"`
		} `json:"page_pic"`
		URLs      map[string]string `json:"urls"`
		MediaInfo *struct {
			StreamURL   string  `json:"stream_url"`
			StreamURLHD string  `json:"stream_url_hd"`
			Duration    float64 `json:"duration"`
		} `json:"media_info"`
	} `json:"page_info"`
}

func parseWeibo(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	targetURL := rawURL
	statusID := extractWeiboStatusID(targetURL)
	needVisitor := false

	// Expand t.cn or mapp.api.weibo.cn/fx/ links first.
	if statusID == "" || strings.Contains(strings.ToLower(targetURL), "mapp.api.weibo.cn/fx/") {
		resp, err := fetcher.Fetch(ctx, FetchRequest{
			URL:             targetURL,
			Headers:         weiboHeaders,
			FollowRedirects: true,
			TLSProfile:      "safari_ios",
		})
		if err != nil {
			return nil, fmt.Errorf("weibo fetch page: %w", err)
		}
		targetURL = resp.FinalURL
		if strings.Contains(strings.ToLower(targetURL), "visitor.passport.weibo") {
			needVisitor = true
		}
		statusID = extractWeiboStatusID(targetURL)
		pageHTML := string(resp.Body)

		// Try extracting $render_data directly from the fetched mobile/fx page.
		if parsed, ok := parseWeiboRenderData(targetURL, pageHTML); ok {
			return parsed, nil
		}
		// Fallback: scan for embedded MP4 URL in fx page.
		if m := weiboDirectMP4Re.FindString(pageHTML); m != "" {
			clean := upgradeHTTPS(strings.ReplaceAll(html.UnescapeString(m), `\/`, `/`))
			return &ParsedMedia{
				Platform:      "weibo",
				NormalizedURL: targetURL,
				Title:         "Weibo Video",
				Kind:          mediakitv1.MediaKind_MEDIA_KIND_VIDEO,
				Assets: []ParsedAsset{{
					ID:          "video-0",
					Label:       "MP4",
					MimeType:    "video/mp4",
					Extension:   "mp4",
					DirectURL:   clean,
					Headers:     weiboHeaders,
					PreferProxy: true,
				}},
			}, nil
		}
		if statusID == "" {
			statusID = extractWeiboStatusID(pageHTML)
		}
	}

	if statusID == "" {
		return nil, errors.New("weibo: failed to extract status id")
	}

	normalizedStatusURL := fmt.Sprintf("https://m.weibo.cn/detail/%s", statusID)
	apiURL := fmt.Sprintf("https://m.weibo.cn/statuses/show?id=%s", statusID)

	if !needVisitor {
		if payload, ok, err := fetchWeiboMobileShow(ctx, apiURL, normalizedStatusURL, "", fetcher); err == nil && ok {
			return buildWeiboMedia(normalizedStatusURL, &payload.Data)
		}
	}

	// Obtain mobile visitor cookies via passport genvisitor2 and retry statuses/show.
	cookieHeader, err := fetchWeiboVisitorCookies(ctx, normalizedStatusURL, fetcher)
	if err != nil {
		return nil, err
	}
	payload, ok, err := fetchWeiboMobileShow(ctx, apiURL, normalizedStatusURL, cookieHeader, fetcher)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("weibo: status api returned ok!=1")
	}
	return buildWeiboMedia(normalizedStatusURL, &payload.Data)
}

func fetchWeiboMobileShow(
	ctx context.Context,
	apiURL, referer, cookieHeader string,
	fetcher Fetcher,
) (*weiboStatusPayload, bool, error) {
	headers := map[string]string{
		"Accept":          "application/json, text/plain, */*",
		"Accept-Language": "zh-CN,zh;q=0.9",
		"Referer":         referer,
		"User-Agent":      weiboHeaders["User-Agent"],
	}
	if cookieHeader != "" {
		headers["Cookie"] = cookieHeader
	}
	resp, err := fetcher.Fetch(ctx, FetchRequest{
		URL:             apiURL,
		Headers:         headers,
		FollowRedirects: true,
		TLSProfile:      "safari_ios",
	})
	if err != nil {
		return nil, false, fmt.Errorf("weibo mobile show api: %w", err)
	}
	if resp.StatusCode != 200 {
		return nil, false, fmt.Errorf("weibo mobile show status %d", resp.StatusCode)
	}

	var payload weiboStatusPayload
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, false, fmt.Errorf("weibo decode status json: %w", err)
	}
	if payload.OK != 1 {
		return &payload, false, nil
	}
	return &payload, true, nil
}

func fetchWeiboVisitorCookies(ctx context.Context, returnURL string, fetcher Fetcher) (string, error) {
	reqIDBytes := make([]byte, 16)
	_, _ = rand.Read(reqIDBytes)
	form := url.Values{
		"cb":         {"visitor_gray_callback"},
		"ver":        {"20250916"},
		"request_id": {hex.EncodeToString(reqIDBytes)},
		"tid":        {""},
		"from":       {"weibo"},
		"webdriver":  {"false"},
		"rid":        {fmt.Sprintf("%d", time.Now().UnixMilli())},
		"return_url": {returnURL},
	}

	resp, err := fetcher.Fetch(ctx, FetchRequest{
		URL:    "https://visitor.passport.weibo.cn/visitor/genvisitor2",
		Method: "POST",
		Headers: map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
			"Referer":      returnURL,
			"User-Agent":   weiboHeaders["User-Agent"],
		},
		Body:            []byte(form.Encode()),
		FollowRedirects: true,
		TLSProfile:      "safari_ios",
	})
	if err != nil {
		return "", fmt.Errorf("weibo genvisitor2: %w", err)
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("weibo genvisitor2 status %d", resp.StatusCode)
	}

	raw := string(resp.Body)
	start := strings.IndexByte(raw, '{')
	end := strings.LastIndexByte(raw, '}')
	if start < 0 || end <= start {
		return "", errors.New("weibo genvisitor2: invalid jsonp payload")
	}

	var visitor weiboVisitorResp
	if err := json.Unmarshal([]byte(raw[start:end+1]), &visitor); err != nil {
		return "", fmt.Errorf("weibo decode visitor json: %w", err)
	}
	if visitor.Retcode != 20000000 || visitor.Data.Sub == "" || visitor.Data.Subp == "" {
		return "", fmt.Errorf("weibo visitor rejected: retcode=%d msg=%s", visitor.Retcode, visitor.Msg)
	}
	return fmt.Sprintf("SUB=%s; SUBP=%s; WEIBOCN_FROM=1110006030", visitor.Data.Sub, visitor.Data.Subp), nil
}

func extractWeiboStatusID(s string) string {
	if m := weiboStatusIDRe.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	if parsed, err := url.Parse(s); err == nil {
		if inner := parsed.Query().Get("url"); inner != "" {
			if m := weiboStatusIDRe.FindStringSubmatch(inner); len(m) == 2 {
				return m[1]
			}
		}
	}
	return ""
}

func parseWeiboRenderData(finalURL, pageHTML string) (*ParsedMedia, bool) {
	m := weiboRenderData.FindStringSubmatch(pageHTML)
	if len(m) < 2 {
		return nil, false
	}
	var wrapper struct {
		Status weiboStatusItem `json:"status"`
	}
	if err := json.Unmarshal([]byte(m[1]), &wrapper); err != nil {
		return nil, false
	}
	media, err := buildWeiboMedia(finalURL, &wrapper.Status)
	if err != nil {
		return nil, false
	}
	return media, true
}

func buildWeiboMedia(normalizedURL string, item *weiboStatusItem) (*ParsedMedia, error) {
	var assets []ParsedAsset
	var cover string
	var duration int64
	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO

	if item.PageInfo != nil {
		cover = upgradeHTTPS(item.PageInfo.PagePic.URL)
		if item.PageInfo.MediaInfo != nil {
			duration = int64(item.PageInfo.MediaInfo.Duration)
			if u := upgradeHTTPS(firstNonEmpty(item.PageInfo.MediaInfo.StreamURLHD, item.PageInfo.MediaInfo.StreamURL)); u != "" {
				assets = append(assets, ParsedAsset{
					ID:          "video-hd",
					Label:       "高清 MP4",
					MimeType:    "video/mp4",
					Extension:   "mp4",
					DirectURL:   u,
					Headers:     weiboHeaders,
					PreferProxy: true,
				})
			}
		}
		if len(assets) == 0 && len(item.PageInfo.URLs) > 0 {
			type candidate struct {
				key   string
				url   string
				score int
			}
			var cands []candidate
			for k, u := range item.PageInfo.URLs {
				if strings.TrimSpace(u) == "" {
					continue
				}
				cands = append(cands, candidate{key: k, url: upgradeHTTPS(u), score: scoreWeiboURLKey(k)})
			}
			sort.Slice(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
			if len(cands) > 0 {
				assets = append(assets, ParsedAsset{
					ID:          "video-" + cands[0].key,
					Label:       weiboQualityLabel(cands[0].key),
					MimeType:    "video/mp4",
					Extension:   "mp4",
					DirectURL:   cands[0].url,
					Headers:     weiboHeaders,
					PreferProxy: true,
				})
			}
		}
	}

	if len(assets) == 0 && len(item.Pics) > 0 {
		kind = mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
		for i, pic := range item.Pics {
			u := upgradeHTTPS(firstNonEmpty(pic.Large.URL, pic.URL))
			if u == "" {
				continue
			}
			if cover == "" {
				cover = u
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("img-%d", i),
				Label:       fmt.Sprintf("图片 %d", i+1),
				MimeType:    "image/jpeg",
				Extension:   "jpg",
				DirectURL:   u,
				Headers:     weiboHeaders,
				IsImage:     true,
				PreferProxy: true,
			})
		}
	}

	if len(assets) == 0 {
		return nil, errors.New("weibo: no video or image assets in status")
	}

	title := stripHTMLTags(firstNonEmpty(item.RawText, item.Text))
	if title == "" && item.PageInfo != nil {
		title = strings.TrimSpace(item.PageInfo.Title)
	}
	if title == "" {
		title = "Weibo " + item.ID
	}

	return &ParsedMedia{
		Platform:        "weibo",
		NormalizedURL:   normalizedURL,
		Title:           title,
		Author:          item.User.ScreenName,
		CoverURL:        cover,
		CoverHeaders:    weiboHeaders,
		DurationSeconds: duration,
		Kind:            kind,
		Assets:          assets,
	}, nil
}

func scoreWeiboURLKey(k string) int {
	lower := strings.ToLower(k)
	switch {
	case strings.Contains(lower, "1080"):
		return 1080
	case strings.Contains(lower, "720"):
		return 720
	case strings.Contains(lower, "hd"):
		return 480
	case strings.Contains(lower, "ld") || strings.Contains(lower, "360"):
		return 360
	default:
		return 100
	}
}

func weiboQualityLabel(k string) string {
	lower := strings.ToLower(k)
	switch {
	case strings.Contains(lower, "1080"):
		return "1080p MP4"
	case strings.Contains(lower, "720"):
		return "720p MP4"
	case strings.Contains(lower, "hd"):
		return "高清 MP4"
	default:
		return "MP4"
	}
}

var htmlTagRe = regexp.MustCompile(`<[^>]+>`)

func stripHTMLTags(s string) string {
	return strings.TrimSpace(html.UnescapeString(htmlTagRe.ReplaceAllString(s, "")))
}
