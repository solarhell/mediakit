package parsers

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

var (
	telegramPostURLRe = regexp.MustCompile(`(?i)^https?://(?:t|telegram)\.me/(?:s/)?([A-Za-z0-9_]+)/(\d+)(?:[/?#]|$)`)
	telegramErrorRe   = regexp.MustCompile(`(?is)<div class="tgme_widget_message_error"[^>]*>(.*?)</div>`)
	telegramVideoRe   = regexp.MustCompile(`(?i)<video[^>]+src=["']([^"']+)["']`)
	telegramAuthorRe  = regexp.MustCompile(`(?is)<a class="tgme_widget_message_owner_name"[^>]*>\s*<span[^>]*>(.*?)</span>\s*</a>`)
	telegramTextRe    = regexp.MustCompile(`(?is)<div class="tgme_widget_message_text[^"]*"[^>]*>(.*?)</div>`)
	telegramThumbRe   = regexp.MustCompile(`(?i)<i class="tgme_widget_message_video_thumb"[^>]*style="[^"]*background-image:url\(["']?([^"')]+)["']?\)`)
	telegramDurRe     = regexp.MustCompile(`(?i)<time class="message_video_duration[^"]*"[^>]*>([^<]+)</time>`)
	telegramPhotoRe   = regexp.MustCompile(`(?i)class="tgme_widget_message_photo_wrap[^"]*"[^>]*style="[^"]*background-image:url\(["']?([^"')]+)["']?\)`)
	telegramHeaders   = map[string]string{
		"Referer":         "https://t.me/",
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8",
		"Accept-Language": "en-US,en;q=0.9",
	}
)

func parseTelegram(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	m := telegramPostURLRe.FindStringSubmatch(strings.TrimSpace(rawURL))
	if len(m) < 3 {
		return nil, errors.New("telegram: invalid channel post url")
	}
	channel, postID := m[1], m[2]
	embedURL := fmt.Sprintf("https://t.me/%s/%s?embed=1&single", channel, postID)

	resp, err := fetcher.Fetch(ctx, FetchRequest{
		URL:             embedURL,
		Headers:         telegramHeaders,
		FollowRedirects: true,
		TLSProfile:      "chrome",
	})
	if err != nil {
		return nil, fmt.Errorf("telegram fetch embed: %w", err)
	}
	if resp.StatusCode == 404 {
		return nil, fmt.Errorf("%w: telegram post not found (404)", ErrNotFound)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("telegram embed status %d", resp.StatusCode)
	}

	pageHTML := string(resp.Body)
	if errMatch := telegramErrorRe.FindStringSubmatch(pageHTML); len(errMatch) >= 2 {
		msg := strings.ToLower(stripHTMLTags(errMatch[1]))
		if strings.Contains(msg, "not found") || strings.Contains(msg, "pornographic") {
			return nil, fmt.Errorf("%w: telegram %s", ErrNotFound, msg)
		}
		return nil, fmt.Errorf("telegram embed error: %s", msg)
	}

	var assets []ParsedAsset
	var cover string
	var duration int64
	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO

	if tm := telegramThumbRe.FindStringSubmatch(pageHTML); len(tm) >= 2 {
		cover = upgradeHTTPS(html.UnescapeString(strings.TrimSpace(tm[1])))
	}
	if dm := telegramDurRe.FindStringSubmatch(pageHTML); len(dm) >= 2 {
		duration = parseColonDuration(dm[1])
	}

	if vm := telegramVideoRe.FindStringSubmatch(pageHTML); len(vm) >= 2 {
		videoURL := upgradeHTTPS(html.UnescapeString(strings.TrimSpace(vm[1])))
		if videoURL != "" {
			assets = append(assets, ParsedAsset{
				ID:          "video-0",
				Label:       "原画 MP4",
				MimeType:    "video/mp4",
				Extension:   "mp4",
				DirectURL:   videoURL,
				Headers:     telegramHeaders,
				PreferProxy: true,
			})
		}
	}

	if len(assets) == 0 {
		seen := make(map[string]struct{})
		for _, pm := range telegramPhotoRe.FindAllStringSubmatch(pageHTML, -1) {
			if len(pm) < 2 {
				continue
			}
			imgURL := upgradeHTTPS(html.UnescapeString(strings.TrimSpace(pm[1])))
			if imgURL == "" {
				continue
			}
			if _, ok := seen[imgURL]; ok {
				continue
			}
			seen[imgURL] = struct{}{}
			if cover == "" {
				cover = imgURL
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("img-%d", len(assets)),
				Label:       fmt.Sprintf("图片 %d", len(assets)+1),
				MimeType:    "image/jpeg",
				Extension:   "jpg",
				DirectURL:   imgURL,
				Headers:     telegramHeaders,
				IsImage:     true,
				PreferProxy: true,
			})
		}
		if len(assets) > 0 {
			kind = mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
		}
	}

	if len(assets) == 0 {
		return nil, errors.New("telegram: no downloadable video or photo found in post")
	}

	author := "@" + channel
	if am := telegramAuthorRe.FindStringSubmatch(pageHTML); len(am) >= 2 {
		if cleaned := stripHTMLTags(am[1]); cleaned != "" {
			author = cleaned
		}
	}
	title := ""
	if tx := telegramTextRe.FindStringSubmatch(pageHTML); len(tx) >= 2 {
		title = stripHTMLTags(tx[1])
	}
	if title == "" {
		title = fmt.Sprintf("%s #%s", author, postID)
	}

	return &ParsedMedia{
		Platform:        "telegram",
		NormalizedURL:   fmt.Sprintf("https://t.me/%s/%s", channel, postID),
		Title:           title,
		Author:          author,
		CoverURL:        cover,
		CoverHeaders:    telegramHeaders,
		DurationSeconds: duration,
		Kind:            kind,
		Assets:          assets,
	}, nil
}

func parseColonDuration(raw string) int64 {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	var total int64
	for _, p := range parts {
		v, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64)
		if err != nil {
			return 0
		}
		total = total*60 + v
	}
	return total
}
