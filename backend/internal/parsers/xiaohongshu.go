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
	xhsInitialStateRe = regexp.MustCompile(`(?s)window\.__INITIAL_STATE__\s*=\s*(\{.*?\})\s*</script>`)
	xhsUndefinedRe    = regexp.MustCompile(`:\s*undefined\b`)
	xhsHeaders        = map[string]string{
		"Referer": "https://www.xiaohongshu.com/",
		"Origin":  "https://www.xiaohongshu.com",
	}
)

// xhsInitialState supports both desktop (note.noteDetailMap) and mobile H5 (noteData.data.noteData).
type xhsInitialState struct {
	Note struct {
		NoteDetailMap map[string]struct {
			Note xhsNote `json:"note"`
		} `json:"noteDetailMap"`
	} `json:"note"`
	NoteData struct {
		Data struct {
			NoteData xhsNote `json:"noteData"`
		} `json:"data"`
	} `json:"noteData"`
}

type xhsStreamSet struct {
	H264 []struct {
		MasterURL string `json:"masterUrl"`
		Height    int    `json:"height"`
	} `json:"h264"`
	H265 []struct {
		MasterURL string `json:"masterUrl"`
		Height    int    `json:"height"`
	} `json:"h265"`
}

type xhsImage struct {
	URL        string `json:"url"`
	URLDefault string `json:"urlDefault"`
	URLPre     string `json:"urlPre"`
	LivePhoto  bool   `json:"livePhoto"`
	InfoList   []struct {
		ImageScene string `json:"imageScene"`
		URL        string `json:"url"`
	} `json:"infoList"`
	Stream *xhsStreamSet `json:"stream"`
}

type xhsNote struct {
	NoteID string `json:"noteId"`
	Type   string `json:"type"` // "video" or "normal"
	Title  string `json:"title"`
	Desc   string `json:"desc"`
	User   struct {
		Nickname      string `json:"nickname"`
		NickNameCamel string `json:"nickName"`
	} `json:"user"`
	ImageList []xhsImage `json:"imageList"`
	Video     *struct {
		Media struct {
			Stream xhsStreamSet `json:"stream"`
		} `json:"media"`
		Capa struct {
			Duration int64 `json:"duration"`
		} `json:"capa"`
	} `json:"video"`
}

func (n *xhsNote) hasContent() bool {
	return n.Title != "" || n.Desc != "" || len(n.ImageList) > 0 || n.Video != nil
}

func (img xhsImage) bestURL() string {
	for _, info := range img.InfoList {
		scene := strings.ToUpper(info.ImageScene)
		if (scene == "WB_DFT" || scene == "H5_DTL") && info.URL != "" {
			return info.URL
		}
	}
	return firstNonEmpty(img.URLDefault, img.URL, img.URLPre)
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
		if entry.Note.hasContent() {
			n := entry.Note
			note = &n
			break
		}
	}
	if note == nil && state.NoteData.Data.NoteData.hasContent() {
		n := state.NoteData.Data.NoteData
		note = &n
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
		cover = upgradeHTTPS(note.ImageList[0].bestURL())
	}

	var assets []ParsedAsset
	kind := mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
	var duration int64

	if note.Type == "video" && note.Video != nil {
		kind = mediakitv1.MediaKind_MEDIA_KIND_VIDEO
		duration = note.Video.Capa.Duration
		assets = appendXHSStreams(assets, note.Video.Media.Stream, "")
	}

	if len(assets) == 0 {
		for i, img := range note.ImageList {
			u := upgradeHTTPS(img.bestURL())
			if u != "" {
				assets = append(assets, ParsedAsset{
					ID:          fmt.Sprintf("img-%d", i),
					Label:       fmt.Sprintf("图片 %d", i+1),
					MimeType:    "image/jpeg",
					Extension:   "jpg",
					DirectURL:   u,
					Headers:     xhsHeaders,
					IsImage:     true,
					PreferProxy: true,
				})
			}
			if img.LivePhoto && img.Stream != nil {
				assets = appendXHSStreams(assets, *img.Stream, fmt.Sprintf("实况 %d ", i+1))
			}
		}
	}

	if len(assets) == 0 {
		return nil, errors.New("xiaohongshu: no video or image assets found")
	}

	normalized := finalURL
	if note.NoteID != "" {
		normalized = "https://www.xiaohongshu.com/explore/" + note.NoteID
	}

	return &ParsedMedia{
		Platform:        "xiaohongshu",
		NormalizedURL:   normalized,
		Title:           title,
		Author:          firstNonEmpty(note.User.Nickname, note.User.NickNameCamel),
		CoverURL:        cover,
		CoverHeaders:    xhsHeaders,
		DurationSeconds: duration,
		Kind:            kind,
		Assets:          assets,
	}, nil
}

func appendXHSStreams(assets []ParsedAsset, stream xhsStreamSet, labelPrefix string) []ParsedAsset {
	added := 0
	for i, s := range stream.H264 {
		if s.MasterURL == "" {
			continue
		}
		label := labelPrefix + "MP4"
		if s.Height > 0 {
			label = fmt.Sprintf("%s%dp", labelPrefix, s.Height)
		}
		assets = append(assets, ParsedAsset{
			ID:          fmt.Sprintf("%sh264-%d", strings.TrimSpace(labelPrefix), i),
			Label:       strings.TrimSpace(label),
			MimeType:    "video/mp4",
			Extension:   "mp4",
			DirectURL:   upgradeHTTPS(s.MasterURL),
			Headers:     xhsHeaders,
			PreferProxy: true,
		})
		added++
	}
	if added == 0 {
		for i, s := range stream.H265 {
			if s.MasterURL == "" {
				continue
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("%sh265-%d", strings.TrimSpace(labelPrefix), i),
				Label:       strings.TrimSpace(labelPrefix + "HEVC MP4"),
				MimeType:    "video/mp4",
				Extension:   "mp4",
				DirectURL:   upgradeHTTPS(s.MasterURL),
				Headers:     xhsHeaders,
				PreferProxy: true,
			})
		}
	}
	return assets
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
