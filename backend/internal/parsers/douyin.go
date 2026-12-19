package parsers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

var (
	douyinIDRe         = regexp.MustCompile(`/(?:video|note|slides|shipin)/(\d+)`)
	douyinModalIDRe    = regexp.MustCompile(`[?&](?:modal_id|aweme_id)=(\d+)`)
	douyinRouterDataRe = regexp.MustCompile(`window\._ROUTER_DATA\s*=\s*(\{.*?\})\s*</script>`)
	douyinVideoURIRe   = regexp.MustCompile(`"uri"\s*:\s*"([a-zA-Z0-9_-]{20,})"`)
)

const douyinMobileUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"

func parseDouyin(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	targetURL := rawURL
	awemeID := extractDouyinID(targetURL)

	// If it's a short link (v.douyin.com), expand it and reuse the 200 OK HTML directly if available.
	if awemeID == "" {
		resp, err := fetcher.Fetch(ctx, FetchRequest{
			URL:             targetURL,
			Headers:         map[string]string{"User-Agent": douyinMobileUA},
			FollowRedirects: true,
			TLSProfile:      "safari_ios",
		})
		if err != nil {
			return nil, fmt.Errorf("douyin expand short url: %w", err)
		}
		targetURL = resp.FinalURL
		awemeID = extractDouyinID(targetURL)
		if awemeID != "" && resp.StatusCode == 200 && len(resp.Body) > 0 {
			if parsed, err := parseDouyinRouterData(awemeID, string(resp.Body)); err == nil {
				resolveDouyinAssets(ctx, parsed, fetcher)
				return parsed, nil
			} else if errors.Is(err, ErrNotFound) {
				return nil, err
			}
		}
	}
	if awemeID == "" {
		return nil, errors.New("douyin: failed to extract aweme_id")
	}

	// Choose share endpoint order based on URL path (/note/ or /slides/ vs /video/).
	shareTypes := []string{"video", "note", "slides"}
	lowerURL := strings.ToLower(targetURL)
	if strings.Contains(lowerURL, "/note/") {
		shareTypes = []string{"note", "slides", "video"}
	} else if strings.Contains(lowerURL, "/slides/") {
		shareTypes = []string{"slides", "note", "video"}
	}

	var lastHTML string
	var lastErr error
	for _, st := range shareTypes {
		shareURL := fmt.Sprintf("https://www.iesdouyin.com/share/%s/%s/", st, awemeID)
		resp, err := fetcher.Fetch(ctx, FetchRequest{
			URL: shareURL,
			Headers: map[string]string{
				"User-Agent": douyinMobileUA,
				"Referer":    "https://www.douyin.com/",
			},
			FollowRedirects: true,
			TLSProfile:      "safari_ios",
		})
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != 200 {
			lastErr = fmt.Errorf("douyin share/%s status %d", st, resp.StatusCode)
			continue
		}
		html := string(resp.Body)
		lastHTML = html
		if parsed, err := parseDouyinRouterData(awemeID, html); err == nil {
			resolveDouyinAssets(ctx, parsed, fetcher)
			return parsed, nil
		} else if errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}

	// Fallback: extract video_id directly from embedded JSON.
	if m := douyinVideoURIRe.FindStringSubmatch(lastHTML); len(m) == 2 {
		playURL := fmt.Sprintf("https://www.iesdouyin.com/aweme/v1/play/?video_id=%s&ratio=1080p&line=0", m[1])
		playURL = resolveDouyinFinalPlayURL(ctx, playURL, fetcher)
		return &ParsedMedia{
			Platform:      "douyin",
			NormalizedURL: fmt.Sprintf("https://www.douyin.com/video/%s", awemeID),
			Title:         "Douyin " + awemeID,
			Kind:          mediakitv1.MediaKind_MEDIA_KIND_VIDEO,
			Assets: []ParsedAsset{{
				ID:          "mp4-1080p",
				Label:       "1080p 无水印",
				MimeType:    "video/mp4",
				Extension:   "mp4",
				DirectURL:   playURL,
				PreferProxy: true,
			}},
		}, nil
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("douyin: failed to locate media payload in page html")
}

func extractDouyinID(u string) string {
	if m := douyinIDRe.FindStringSubmatch(u); len(m) == 2 {
		return m[1]
	}
	if m := douyinModalIDRe.FindStringSubmatch(u); len(m) == 2 {
		return m[1]
	}
	return ""
}

func parseDouyinRouterData(awemeID, html string) (*ParsedMedia, error) {
	m := douyinRouterDataRe.FindStringSubmatch(html)
	if len(m) < 2 {
		return nil, errors.New("douyin: router data not found")
	}
	var root struct {
		LoaderData map[string]json.RawMessage `json:"loaderData"`
	}
	if err := json.Unmarshal([]byte(m[1]), &root); err != nil {
		return nil, err
	}

	type douyinImg struct {
		URLList []string `json:"url_list"`
	}
	type awemeItem struct {
		Desc     string `json:"desc"`
		Duration int64  `json:"duration"`
		Author   struct {
			Nickname string `json:"nickname"`
		} `json:"author"`
		Video struct {
			PlayAddr struct {
				URI     string   `json:"uri"`
				URLList []string `json:"url_list"`
			} `json:"play_addr"`
			Cover douyinImg `json:"cover"`
		} `json:"video"`
		Music struct {
			PlayURL douyinImg `json:"play_url"`
		} `json:"music"`
		Images     []douyinImg `json:"images"`
		ImageInfos []douyinImg `json:"image_infos"`
	}

	type filterEntry struct {
		FilterReason string `json:"filter_reason"`
		Notice       string `json:"notice"`
		DetailMsg    string `json:"detail_msg"`
	}

	var item *awemeItem
	var filterNotice string
	for _, raw := range root.LoaderData {
		var page struct {
			VideoInfoRes struct {
				ItemList   []awemeItem   `json:"item_list"`
				FilterList []filterEntry `json:"filter_list"`
			} `json:"videoInfoRes"`
			NoteInfoRes struct {
				ItemList   []awemeItem   `json:"item_list"`
				FilterList []filterEntry `json:"filter_list"`
			} `json:"noteInfoRes"`
		}
		if err := json.Unmarshal(raw, &page); err == nil {
			if len(page.VideoInfoRes.ItemList) > 0 {
				item = &page.VideoInfoRes.ItemList[0]
				break
			}
			if len(page.NoteInfoRes.ItemList) > 0 {
				item = &page.NoteInfoRes.ItemList[0]
				break
			}
			if filterNotice == "" && len(page.VideoInfoRes.FilterList) > 0 {
				f := page.VideoInfoRes.FilterList[0]
				filterNotice = firstNonEmpty(f.Notice, f.DetailMsg, f.FilterReason)
			}
			if filterNotice == "" && len(page.NoteInfoRes.FilterList) > 0 {
				f := page.NoteInfoRes.FilterList[0]
				filterNotice = firstNonEmpty(f.Notice, f.DetailMsg, f.FilterReason)
			}
		}
	}
	if item == nil {
		if filterNotice != "" {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, filterNotice)
		}
		return nil, errors.New("douyin: item_list empty")
	}

	title := strings.TrimSpace(item.Desc)
	if title == "" {
		title = "Douyin " + awemeID
	}

	imgList := item.Images
	if len(imgList) == 0 {
		imgList = item.ImageInfos
	}

	var cover string
	if len(item.Video.Cover.URLList) > 0 {
		cover = item.Video.Cover.URLList[0]
	} else if len(imgList) > 0 && len(imgList[0].URLList) > 0 {
		cover = imgList[0].URLList[0]
	}

	var assets []ParsedAsset
	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO

	if len(imgList) > 0 {
		kind = mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
		for i, img := range imgList {
			if len(img.URLList) == 0 {
				continue
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("img-%d", i),
				Label:       fmt.Sprintf("图片 %d", i+1),
				MimeType:    "image/jpeg",
				Extension:   "jpg",
				DirectURL:   img.URLList[0],
				IsImage:     true,
				PreferProxy: false,
			})
		}
	} else {
		var videoURL string
		if len(item.Video.PlayAddr.URLList) > 0 {
			videoURL = strings.Replace(item.Video.PlayAddr.URLList[0], "/playwm/", "/play/", 1)
		} else if item.Video.PlayAddr.URI != "" {
			videoURL = fmt.Sprintf("https://www.iesdouyin.com/aweme/v1/play/?video_id=%s&ratio=1080p&line=0", item.Video.PlayAddr.URI)
		}
		if videoURL != "" {
			assets = append(assets, ParsedAsset{
				ID:          "video-1080p",
				Label:       "1080p 无水印",
				MimeType:    "video/mp4",
				Extension:   "mp4",
				DirectURL:   videoURL,
				PreferProxy: true,
			})
		}
	}

	if len(item.Music.PlayURL.URLList) > 0 && item.Music.PlayURL.URLList[0] != "" {
		assets = append(assets, ParsedAsset{
			ID:          "audio-bgm",
			Label:       "背景音乐 (mp3)",
			MimeType:    "audio/mpeg",
			Extension:   "mp3",
			DirectURL:   item.Music.PlayURL.URLList[0],
			PreferProxy: true,
		})
	}

	if len(assets) == 0 {
		return nil, errors.New("douyin: no assets in item")
	}

	return &ParsedMedia{
		Platform:        "douyin",
		NormalizedURL:   fmt.Sprintf("https://www.douyin.com/video/%s", awemeID),
		Title:           title,
		Author:          item.Author.Nickname,
		CoverURL:        cover,
		DurationSeconds: item.Duration / 1000,
		Kind:            kind,
		Assets:          assets,
	}, nil
}

func resolveDouyinAssets(ctx context.Context, media *ParsedMedia, fetcher Fetcher) {
	if media == nil || fetcher == nil {
		return
	}
	for i := range media.Assets {
		if strings.HasPrefix(media.Assets[i].MimeType, "video/") {
			media.Assets[i].DirectURL = resolveDouyinFinalPlayURL(ctx, media.Assets[i].DirectURL, fetcher)
		}
	}
}

// resolveDouyinFinalPlayURL resolves Douyin's /aweme/v1/play/ 302 redirect once at parse time
// so video players & Range requests stream directly from the final CDN URL without repeating
// a 302 round-trip on every media chunk.
func resolveDouyinFinalPlayURL(ctx context.Context, rawPlayURL string, fetcher Fetcher) string {
	if rawPlayURL == "" || !strings.Contains(rawPlayURL, "/aweme/v1/play") {
		return rawPlayURL
	}
	resp, err := fetcher.Fetch(ctx, FetchRequest{
		URL: rawPlayURL,
		Headers: map[string]string{
			"User-Agent": douyinMobileUA,
			"Range":      "bytes=0-0",
		},
		FollowRedirects: false,
		TLSProfile:      "safari_ios",
	})
	if err != nil || resp == nil {
		return rawPlayURL
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		for k, v := range resp.Headers {
			if strings.EqualFold(k, "location") {
				loc := strings.TrimSpace(v)
				if strings.HasPrefix(loc, "https://") || strings.HasPrefix(loc, "http://") {
					return loc
				}
			}
		}
	}
	return rawPlayURL
}
