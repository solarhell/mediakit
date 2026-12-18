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
	xhsInitialStateRe = regexp.MustCompile(`window\.__INITIAL_STATE__\s*=\s*(\{.*?\})\s*</script>`)
	xhsUndefinedRe    = regexp.MustCompile(`:\s*undefined\b`)
	xhsHeaders        = map[string]string{
		"Referer": "https://www.xiaohongshu.com/",
		"Origin":  "https://www.xiaohongshu.com",
	}
)

type xhsInitialState struct {
	Note struct {
		NoteDetailMap map[string]struct {
			Note xhsNote `json:"note"`
		} `json:"noteDetailMap"`
	} `json:"note"`
}

type xhsNote struct {
	NoteID string `json:"noteId"`
	Type   string `json:"type"` // "video" or "normal"
	Title  string `json:"title"`
	Desc   string `json:"desc"`
	User   struct {
		Nickname string `json:"nickname"`
	} `json:"user"`
	ImageList []struct {
		URLDefault string `json:"urlDefault"`
		URLPre     string `json:"urlPre"`
	} `json:"imageList"`
	Video *struct {
		Media struct {
			Stream struct {
				H264 []struct {
					MasterURL string `json:"masterUrl"`
					Height    int    `json:"height"`
				} `json:"h264"`
				H265 []struct {
					MasterURL string `json:"masterUrl"`
					Height    int    `json:"height"`
				} `json:"h265"`
			} `json:"stream"`
		} `json:"media"`
		Capa struct {
			Duration int64 `json:"duration"`
		} `json:"capa"`
	} `json:"video"`
}

func parseXiaohongshu(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	// Use Safari_IOS TLS profile (proven most reliable against XHS anti-bot).
	resp, err := fetcher.Fetch(ctx, FetchRequest{
		URL:             rawURL,
		Headers:         xhsHeaders,
		FollowRedirects: true,
		TLSProfile:      "safari_ios",
	})
	if err != nil {
		return nil, fmt.Errorf("xiaohongshu fetch page: %w", err)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("xiaohongshu page status %d", resp.StatusCode)
	}
	if len(resp.Body) == 0 {
		return nil, errors.New("xiaohongshu: empty response body (egress IP likely blocked)")
	}

	return parseXiaohongshuHTML(resp.FinalURL, string(resp.Body))
}

func parseXiaohongshuHTML(finalURL, html string) (*ParsedMedia, error) {
	m := xhsInitialStateRe.FindStringSubmatch(html)
	if len(m) < 2 {
		return nil, errors.New("xiaohongshu: window.__INITIAL_STATE__ not found")
	}

	cleanedJSON := xhsUndefinedRe.ReplaceAllString(m[1], ":null")
	var state xhsInitialState
	if err := json.Unmarshal([]byte(cleanedJSON), &state); err != nil {
		return nil, fmt.Errorf("xiaohongshu decode initial state: %w", err)
	}

	var note *xhsNote
	for _, entry := range state.Note.NoteDetailMap {
		if entry.Note.Title != "" || entry.Note.Desc != "" || len(entry.Note.ImageList) > 0 || entry.Note.Video != nil {
			n := entry.Note
			note = &n
			break
		}
	}
	if note == nil {
		return nil, errors.New("xiaohongshu: note detail not found in initial state")
	}

	title := strings.TrimSpace(note.Title)
	if title == "" {
		title = strings.TrimSpace(note.Desc)
	}
	if title == "" {
		title = "Xiaohongshu " + note.NoteID
	}

	var cover string
	if len(note.ImageList) > 0 {
		cover = firstNonEmpty(note.ImageList[0].URLDefault, note.ImageList[0].URLPre)
		cover = upgradeHTTPS(cover)
	}

	var assets []ParsedAsset
	kind := mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
	var duration int64

	if note.Type == "video" && note.Video != nil {
		kind = mediakitv1.MediaKind_MEDIA_KIND_VIDEO
		duration = note.Video.Capa.Duration
		for i, s := range note.Video.Media.Stream.H264 {
			if s.MasterURL == "" {
				continue
			}
			label := "MP4"
			if s.Height > 0 {
				label = fmt.Sprintf("%dp", s.Height)
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("h264-%d", i),
				Label:       label,
				MimeType:    "video/mp4",
				Extension:   "mp4",
				DirectURL:   upgradeHTTPS(s.MasterURL),
				Headers:     xhsHeaders,
				PreferProxy: true,
			})
		}
		if len(assets) == 0 {
			for i, s := range note.Video.Media.Stream.H265 {
				if s.MasterURL == "" {
					continue
				}
				assets = append(assets, ParsedAsset{
					ID:          fmt.Sprintf("h265-%d", i),
					Label:       "HEVC MP4",
					MimeType:    "video/mp4",
					Extension:   "mp4",
					DirectURL:   upgradeHTTPS(s.MasterURL),
					Headers:     xhsHeaders,
					PreferProxy: true,
				})
			}
		}
	} else {
		for i, img := range note.ImageList {
			u := upgradeHTTPS(firstNonEmpty(img.URLDefault, img.URLPre))
			if u == "" {
				continue
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("img-%d", i),
				Label:       fmt.Sprintf("图片 %d", i+1),
				MimeType:    "image/webp",
				Extension:   "webp",
				DirectURL:   u,
				Headers:     xhsHeaders,
				IsImage:     true,
				PreferProxy: true,
			})
		}
	}

	if len(assets) == 0 {
		return nil, errors.New("xiaohongshu: no media assets extracted")
	}

	return &ParsedMedia{
		Platform:        "xiaohongshu",
		NormalizedURL:   finalURL,
		Title:           title,
		Author:          note.User.Nickname,
		CoverURL:        cover,
		CoverHeaders:    xhsHeaders,
		DurationSeconds: duration,
		Kind:            kind,
		Assets:          assets,
	}, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func upgradeHTTPS(u string) string {
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}
