package parsers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

var (
	bvidRe = regexp.MustCompile(`BV[0-9A-Za-z]{10}`)
	biliHeaders = map[string]string{
		"Referer":    "https://www.bilibili.com/",
		"Origin":     "https://www.bilibili.com",
		"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
	}
)

type biliViewResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Bvid     string `json:"bvid"`
		Title    string `json:"title"`
		Pic      string `json:"pic"`
		Duration int64  `json:"duration"`
		Cid      int64  `json:"cid"`
		Owner    struct {
			Name string `json:"name"`
		} `json:"owner"`
		Pages []struct {
			Cid      int64  `json:"cid"`
			Page     int    `json:"page"`
			Part     string `json:"part"`
			Duration int64  `json:"duration"`
		} `json:"pages"`
	} `json:"data"`
}

type biliPlayURLResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Quality int `json:"quality"`
		Durl    []struct {
			URL  string `json:"url"`
			Size int64  `json:"size"`
		} `json:"durl"`
		Dash *struct {
			Video []struct {
				ID             int      `json:"id"`
				BaseURL        string   `json:"baseUrl"`
				BaseURLSnake   string   `json:"base_url"`
				BackupURL      []string `json:"backupUrl"`
				BackupURLSnake []string `json:"backup_url"`
				Height         int      `json:"height"`
			} `json:"video"`
			Audio []struct {
				ID             int      `json:"id"`
				BaseURL        string   `json:"baseUrl"`
				BaseURLSnake   string   `json:"base_url"`
				BackupURL      []string `json:"backupUrl"`
				BackupURLSnake []string `json:"backup_url"`
			} `json:"audio"`
		} `json:"dash"`
	} `json:"data"`
}

func parseBilibili(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	targetURL := rawURL
	bvid := bvidRe.FindString(targetURL)
	if bvid == "" {
		// Expand short links such as b23.tv.
		resp, err := fetcher.Fetch(ctx, FetchRequest{
			URL:             targetURL,
			FollowRedirects: true,
			TLSProfile:      "chrome",
		})
		if err != nil {
			return nil, fmt.Errorf("bilibili expand short url: %w", err)
		}
		targetURL = resp.FinalURL
		bvid = bvidRe.FindString(targetURL)
		if bvid == "" {
			bvid = bvidRe.FindString(string(resp.Body))
		}
	}
	if bvid == "" {
		return nil, errors.New("bilibili: failed to extract bvid")
	}

	pageNum := extractBiliPage(targetURL)
	viewResp, err := fetcher.Fetch(ctx, FetchRequest{
		URL:             fmt.Sprintf("https://api.bilibili.com/x/web-interface/view?bvid=%s", url.QueryEscape(bvid)),
		Headers:         biliHeaders,
		FollowRedirects: true,
		TLSProfile:      "chrome",
	})
	if err != nil {
		return nil, fmt.Errorf("bilibili view api: %w", err)
	}
	if viewResp.StatusCode != 200 {
		return nil, fmt.Errorf("bilibili view api status %d", viewResp.StatusCode)
	}

	var view biliViewResp
	if err := json.Unmarshal(viewResp.Body, &view); err != nil {
		return nil, fmt.Errorf("bilibili decode view: %w", err)
	}
	if view.Code != 0 || view.Data.Cid == 0 {
		return nil, fmt.Errorf("bilibili view error %d: %s", view.Code, view.Message)
	}

	cid := view.Data.Cid
	duration := view.Data.Duration
	title := view.Data.Title
	for _, p := range view.Data.Pages {
		if p.Page == pageNum {
			cid = p.Cid
			if p.Duration > 0 {
				duration = p.Duration
			}
			if len(view.Data.Pages) > 1 && p.Part != "" {
				title = fmt.Sprintf("%s - P%d %s", view.Data.Title, p.Page, p.Part)
			}
			break
		}
	}

	// Request html5 progressive MP4 stream first (single file with audio, browser-friendly).
	playEndpoint := fmt.Sprintf(
		"https://api.bilibili.com/x/player/playurl?bvid=%s&cid=%d&qn=80&fnval=1&platform=html5&high_quality=1",
		url.QueryEscape(bvid), cid,
	)
	playResp, err := fetcher.Fetch(ctx, FetchRequest{
		URL:             playEndpoint,
		Headers:         biliHeaders,
		FollowRedirects: true,
		TLSProfile:      "chrome",
	})
	if err != nil {
		return nil, fmt.Errorf("bilibili playurl api: %w", err)
	}
	if playResp.StatusCode != 200 {
		return nil, fmt.Errorf("bilibili playurl status %d", playResp.StatusCode)
	}

	var play biliPlayURLResp
	if err := json.Unmarshal(playResp.Body, &play); err != nil {
		return nil, fmt.Errorf("bilibili decode playurl: %w", err)
	}
	if play.Code != 0 {
		return nil, fmt.Errorf("bilibili playurl error %d: %s", play.Code, play.Message)
	}

	var assets []ParsedAsset
	for i, d := range play.Data.Durl {
		if d.URL == "" {
			continue
		}
		assets = append(assets, ParsedAsset{
			ID:          fmt.Sprintf("mp4-%d", i),
			Label:       biliQualityLabel(play.Data.Quality),
			MimeType:    "video/mp4",
			Extension:   "mp4",
			SizeBytes:   d.Size,
			DirectURL:   d.URL,
			Headers:     biliHeaders,
			PreferProxy: true,
		})
	}
	if len(assets) == 0 && play.Data.Dash != nil {
		for i, v := range play.Data.Dash.Video {
			streamURL := pickBestBiliCDN(firstNonEmpty(v.BaseURL, v.BaseURLSnake), v.BackupURL, v.BackupURLSnake)
			if streamURL == "" {
				continue
			}
			label := fmt.Sprintf("%dp (视频轨)", v.Height)
			if v.Height == 0 {
				label = fmt.Sprintf("Video %d", i+1)
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("dash-v-%d", i),
				Label:       label,
				MimeType:    "video/mp4",
				Extension:   "mp4",
				DirectURL:   streamURL,
				Headers:     biliHeaders,
				PreferProxy: true,
			})
		}
		for i, a := range play.Data.Dash.Audio {
			streamURL := pickBestBiliCDN(firstNonEmpty(a.BaseURL, a.BaseURLSnake), a.BackupURL, a.BackupURLSnake)
			if streamURL == "" {
				continue
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("dash-a-%d", i),
				Label:       "音频 (m4a)",
				MimeType:    "audio/mp4",
				Extension:   "m4a",
				DirectURL:   streamURL,
				Headers:     biliHeaders,
				PreferProxy: true,
			})
		}
	}

	// Supplement a standalone M4A audio track via DASH when progressive MP4 succeeded.
	if len(assets) > 0 && play.Data.Dash == nil {
		dashEndpoint := fmt.Sprintf(
			"https://api.bilibili.com/x/player/playurl?bvid=%s&cid=%d&qn=80&fnval=16&fourk=1",
			url.QueryEscape(bvid), cid,
		)
		if dashResp, err := fetcher.Fetch(ctx, FetchRequest{
			URL:             dashEndpoint,
			Headers:         biliHeaders,
			FollowRedirects: true,
			TLSProfile:      "chrome",
		}); err == nil && dashResp.StatusCode == 200 {
			var dashPlay biliPlayURLResp
			if json.Unmarshal(dashResp.Body, &dashPlay) == nil && dashPlay.Code == 0 && dashPlay.Data.Dash != nil {
				for _, a := range dashPlay.Data.Dash.Audio {
					streamURL := pickBestBiliCDN(firstNonEmpty(a.BaseURL, a.BaseURLSnake), a.BackupURL, a.BackupURLSnake)
					if streamURL != "" {
						assets = append(assets, ParsedAsset{
							ID:          "dash-a-0",
							Label:       "纯音频 (m4a)",
							MimeType:    "audio/mp4",
							Extension:   "m4a",
							DirectURL:   streamURL,
							Headers:     biliHeaders,
							PreferProxy: true,
						})
						break
					}
				}
			}
		}
	}

	if len(assets) == 0 {
		return nil, errors.New("bilibili: no playable streams returned")
	}

	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO
	var pages []ParsedPage
	var activePage int32
	if len(view.Data.Pages) > 1 {
		kind = mediakitv1.MediaKind_MEDIA_KIND_MULTI_PART
		activePage = int32(pageNum)
		pages = make([]ParsedPage, 0, len(view.Data.Pages))
		for _, p := range view.Data.Pages {
			partTitle := strings.TrimSpace(p.Part)
			if partTitle == "" {
				partTitle = fmt.Sprintf("P%d", p.Page)
			}
			pages = append(pages, ParsedPage{
				Index:           int32(p.Page),
				Title:           partTitle,
				DurationSeconds: p.Duration,
				URL:             fmt.Sprintf("https://www.bilibili.com/video/%s?p=%d", bvid, p.Page),
			})
		}
	}

	normalized := fmt.Sprintf("https://www.bilibili.com/video/%s", bvid)
	if pageNum > 1 {
		normalized = fmt.Sprintf("%s?p=%d", normalized, pageNum)
	}

	cover := view.Data.Pic
	if strings.HasPrefix(cover, "http://") {
		cover = "https://" + strings.TrimPrefix(cover, "http://")
	}

	return &ParsedMedia{
		Platform:        "bilibili",
		NormalizedURL:   normalized,
		Title:           title,
		Author:          view.Data.Owner.Name,
		CoverURL:        cover,
		CoverHeaders:    biliHeaders,
		DurationSeconds: duration,
		Kind:            kind,
		Assets:          assets,
		Pages:           pages,
		ActivePage:      activePage,
	}, nil
}

func extractBiliPage(rawURL string) int {
	u, err := url.Parse(rawURL)
	if err != nil {
		return 1
	}
	if p, err := strconv.Atoi(u.Query().Get("p")); err == nil && p > 0 {
		return p
	}
	return 1
}

func biliQualityLabel(qn int) string {
	switch qn {
	case 120:
		return "4K"
	case 116, 112, 80:
		return "1080p"
	case 64:
		return "720p"
	case 32:
		return "480p"
	case 16:
		return "360p"
	default:
		return "MP4"
	}
}

// pickBestBiliCDN avoids China PCDN/MCDN nodes (e.g. *.mcdn.bilivideo.cn:8082)
// that global edge proxies cannot reach, preferring standard port-443 upos-* CDN mirrors.
func pickBestBiliCDN(primary string, backupGroups ...[]string) string {
	candidates := make([]string, 0, 4)
	if strings.TrimSpace(primary) != "" {
		candidates = append(candidates, primary)
	}
	for _, group := range backupGroups {
		for _, u := range group {
			if strings.TrimSpace(u) != "" {
				candidates = append(candidates, u)
			}
		}
	}
	best := ""
	bestScore := -100
	for _, raw := range candidates {
		score := scoreBiliCDN(raw)
		if score > bestScore {
			bestScore = score
			best = raw
		}
	}
	return best
}

func scoreBiliCDN(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return -50
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	score := 0
	if port == "" || port == "443" {
		score += 20
	} else {
		score -= 30
	}
	if strings.Contains(host, "mcdn.") || strings.Contains(host, "szbdyd.") || strings.Contains(host, "pcdn") {
		score -= 40
	}
	if strings.HasPrefix(host, "upos-") {
		score += 30
	}
	if strings.Contains(host, ".bilivideo.com") {
		score += 15
	}
	return score
}
