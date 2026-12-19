package parsers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

var (
	kuaishouQualityRe = regexp.MustCompile(`(?i)(\d{3,4})p`)
	kuaishouHeaders   = map[string]string{
		"Referer":         "https://www.kuaishou.com/",
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
	}
)

func parseKuaishou(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	resp, err := fetcher.Fetch(ctx, FetchRequest{
		URL:             rawURL,
		Headers:         kuaishouHeaders,
		FollowRedirects: true,
		TLSProfile:      "chrome",
	})
	if err != nil {
		return nil, fmt.Errorf("kuaishou fetch page: %w", err)
	}
	if resp.StatusCode == 404 {
		return nil, fmt.Errorf("%w: kuaishou photo not found (404)", ErrNotFound)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("kuaishou page status %d", resp.StatusCode)
	}

	return parseKuaishouHTML(resp.FinalURL, string(resp.Body))
}

func parseKuaishouHTML(finalURL, pageHTML string) (*ParsedMedia, error) {
	markers := []string{
		"window.INIT_STATE =",
		"window.INIT_STATE=",
		"window.__APOLLO_STATE__ =",
		"window.__APOLLO_STATE__=",
	}

	var photo map[string]any
	for _, marker := range markers {
		rawJSON, ok := extractBalancedJSONAfter(pageHTML, marker)
		if !ok {
			continue
		}
		var state any
		if err := json.Unmarshal([]byte(rawJSON), &state); err != nil {
			continue
		}
		if found := findKuaishouPhoto(state); found != nil {
			photo = found
			break
		}
	}
	if photo == nil {
		return nil, errors.New("kuaishou: embedded photo state not found")
	}

	type videoCand struct {
		url      string
		label    string
		priority int
		quality  int
		bitrate  int64
	}
	var cands []videoCand
	seen := make(map[string]struct{})
	addCand := func(u, label string, priority int, bitrate int64) {
		u = upgradeHTTPS(strings.TrimSpace(u))
		if u == "" {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		q := 0
		if m := kuaishouQualityRe.FindStringSubmatch(label); len(m) == 2 {
			q, _ = strconv.Atoi(m[1])
		}
		cands = append(cands, videoCand{
			url:      u,
			label:    label,
			priority: priority,
			quality:  q,
			bitrate:  bitrate,
		})
	}

	for i, u := range extractKuaishouURLEntries(photo["mainMvUrls"]) {
		addCand(u, "原画 MP4", 100-i, 0)
	}

	if manifest, ok := photo["manifest"].(map[string]any); ok {
		if sets, ok := manifest["adaptationSet"].([]any); ok {
			for _, rawSet := range sets {
				setMap, ok := rawSet.(map[string]any)
				if !ok {
					continue
				}
				reps, ok := setMap["representation"].([]any)
				if !ok {
					continue
				}
				for _, rawRep := range reps {
					rep, ok := rawRep.(map[string]any)
					if !ok {
						continue
					}
					label := firstNonEmpty(asString(rep["qualityType"]), asString(rep["qualityLabel"]), "MP4")
					bitrate := asInt64(rep["avgBitrate"])
					if u := asString(rep["url"]); u != "" {
						addCand(u, label, 20, bitrate)
					}
					if backups, ok := rep["backupUrl"].([]any); ok {
						for _, b := range backups {
							if u := asString(b); u != "" {
								addCand(u, label, 10, bitrate)
							}
						}
					}
				}
			}
		}
	}

	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].priority != cands[j].priority {
			return cands[i].priority > cands[j].priority
		}
		if cands[i].quality != cands[j].quality {
			return cands[i].quality > cands[j].quality
		}
		return cands[i].bitrate > cands[j].bitrate
	})

	var assets []ParsedAsset
	if len(cands) > 0 {
		label := cands[0].label
		if label == "" {
			label = "原画 MP4"
		}
		assets = append(assets, ParsedAsset{
			ID:          "video-0",
			Label:       label,
			MimeType:    "video/mp4",
			Extension:   "mp4",
			DirectURL:   cands[0].url,
			Headers:     kuaishouHeaders,
			PreferProxy: true,
		})
	}

	if st, ok := photo["soundTrack"].(map[string]any); ok {
		if audios := extractKuaishouURLEntries(st["audioUrls"]); len(audios) > 0 {
			assets = append(assets, ParsedAsset{
				ID:          "audio-0",
				Label:       "原声音频",
				MimeType:    "audio/mpeg",
				Extension:   "mp3",
				DirectURL:   upgradeHTTPS(audios[0]),
				Headers:     kuaishouHeaders,
				PreferProxy: true,
			})
		}
	}

	if len(assets) == 0 {
		return nil, errors.New("kuaishou: no playable video or audio urls found")
	}

	cover := ""
	if covers := extractKuaishouURLEntries(photo["coverUrls"]); len(covers) > 0 {
		cover = upgradeHTTPS(covers[0])
	} else if covers := extractKuaishouURLEntries(photo["webpCoverUrls"]); len(covers) > 0 {
		cover = upgradeHTTPS(covers[0])
	}

	duration := asInt64(photo["duration"])
	if duration > 1000 {
		duration = (duration + 500) / 1000
	}

	title := strings.TrimSpace(asString(photo["caption"]))
	if title == "" {
		title = "快手视频"
	}

	author := ""
	if authorObj, ok := photo["author"].(map[string]any); ok {
		author = firstNonEmpty(asString(authorObj["name"]), asString(authorObj["user_name"]))
	}

	return &ParsedMedia{
		Platform:        "kuaishou",
		NormalizedURL:   finalURL,
		Title:           title,
		Author:          author,
		CoverURL:        cover,
		CoverHeaders:    kuaishouHeaders,
		DurationSeconds: duration,
		Kind:            mediakitv1.MediaKind_MEDIA_KIND_VIDEO,
		Assets:          assets,
	}, nil
}

func findKuaishouPhoto(root any) map[string]any {
	queue := []any{root}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		switch v := cur.(type) {
		case map[string]any:
			if hasKuaishouMedia(v) {
				return v
			}
			if nested, ok := v["photo"].(map[string]any); ok && hasKuaishouMedia(nested) {
				return nested
			}
			for _, child := range v {
				queue = append(queue, child)
			}
		case []any:
			queue = append(queue, v...)
		}
	}
	return nil
}

func hasKuaishouMedia(m map[string]any) bool {
	_, hasMain := m["mainMvUrls"]
	_, hasManifest := m["manifest"]
	return hasMain || hasManifest
}

func extractKuaishouURLEntries(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			if u := strings.TrimSpace(asString(m["url"])); u != "" {
				out = append(out, u)
			}
		} else if s := strings.TrimSpace(asString(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func extractBalancedJSONAfter(s, marker string) (string, bool) {
	idx := strings.Index(s, marker)
	if idx < 0 {
		return "", false
	}
	start := strings.IndexByte(s[idx+len(marker):], '{')
	if start < 0 {
		return "", false
	}
	start += idx + len(marker)

	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1], true
			}
		}
	}
	return "", false
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}
