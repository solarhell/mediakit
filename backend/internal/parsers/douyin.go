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
	douyinIDRe         = regexp.MustCompile(`/(?:video|note|slides)/(\d+)`)
	douyinModalIDRe    = regexp.MustCompile(`modal_id=(\d+)`)
	douyinRouterDataRe = regexp.MustCompile(`window\._ROUTER_DATA\s*=\s*(\{.*?\})\s*</script>`)
	douyinVideoURIRe   = regexp.MustCompile(`"uri"\s*:\s*"([a-zA-Z0-9_-]{20,})"`)
)

const douyinMobileUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"

func parseDouyin(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	targetURL := rawURL
	awemeID := extractDouyinID(targetURL)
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
	}
	if awemeID == "" {
		return nil, errors.New("douyin: failed to extract aweme_id")
	}

	shareURL := fmt.Sprintf("https://www.iesdouyin.com/share/video/%s/", awemeID)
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
		return nil, fmt.Errorf("douyin fetch share page: %w", err)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("douyin share page status %d", resp.StatusCode)
	}

	html := string(resp.Body)
	if parsed, ok := parseDouyinRouterData(awemeID, html); ok {
		return parsed, nil
	}

	// Fallback: extract video_id directly from embedded JSON.
	if m := douyinVideoURIRe.FindStringSubmatch(html); len(m) == 2 {
		playURL := fmt.Sprintf("https://www.iesdouyin.com/aweme/v1/play/?video_id=%s&ratio=1080p&line=0", m[1])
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
				PreferProxy: false,
			}},
		}, nil
	}

	return nil, errors.New("douyin: failed to locate video payload in page html")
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

func parseDouyinRouterData(awemeID, html string) (*ParsedMedia, bool) {
	m := douyinRouterDataRe.FindStringSubmatch(html)
	if len(m) < 2 {
		return nil, false
	}
	var root struct {
		LoaderData map[string]json.RawMessage `json:"loaderData"`
	}
	if err := json.Unmarshal([]byte(m[1]), &root); err != nil {
		return nil, false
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
			Cover struct {
				URLList []string `json:"url_list"`
			} `json:"cover"`
		} `json:"video"`
		Music struct {
			PlayURL struct {
				URLList []string `json:"url_list"`
			} `json:"play_url"`
		} `json:"music"`
		Images []struct {
			URLList []string `json:"url_list"`
		} `json:"images"`
	}

	var item *awemeItem
	for _, raw := range root.LoaderData {
		var page struct {
			VideoInfoRes struct {
				ItemList []awemeItem `json:"item_list"`
			} `json:"videoInfoRes"`
		}
		if err := json.Unmarshal(raw, &page); err == nil && len(page.VideoInfoRes.ItemList) > 0 {
			item = &page.VideoInfoRes.ItemList[0]
			break
		}
	}
	if item == nil {
		return nil, false
	}

	title := strings.TrimSpace(item.Desc)
	if title == "" {
		title = "Douyin " + awemeID
	}
	var cover string
	if len(item.Video.Cover.URLList) > 0 {
		cover = item.Video.Cover.URLList[0]
	}

	var assets []ParsedAsset
	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO

	if len(item.Images) > 0 {
		kind = mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
		for i, img := range item.Images {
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
				PreferProxy: false,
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
			PreferProxy: false,
		})
	}

	if len(assets) == 0 {
		return nil, false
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
	}, true
}
