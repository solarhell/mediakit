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

var xStatusRe = regexp.MustCompile(`(?i)(?:x\.com|twitter\.com)/(?:i/web|[^/]+)/status/(\d+)`)

type fxTweetResp struct {
	Code  int `json:"code"`
	Tweet struct {
		ID     string `json:"id"`
		URL    string `json:"url"`
		Text   string `json:"text"`
		Author struct {
			Name       string `json:"name"`
			ScreenName string `json:"screen_name"`
		} `json:"author"`
		Media *struct {
			Videos []struct {
				URL          string  `json:"url"`
				ThumbnailURL string  `json:"thumbnail_url"`
				Duration     float64 `json:"duration"`
				Width        int     `json:"width"`
				Height       int     `json:"height"`
				Format       string  `json:"format"`
			} `json:"videos"`
			Photos []struct {
				URL string `json:"url"`
			} `json:"photos"`
		} `json:"media"`
	} `json:"tweet"`
}

func parseX(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	targetURL := rawURL
	tweetID := extractXTweetID(targetURL)
	if tweetID == "" {
		// Expand t.co short links.
		resp, err := fetcher.Fetch(ctx, FetchRequest{
			URL:             targetURL,
			FollowRedirects: true,
			TLSProfile:      "chrome",
		})
		if err != nil {
			return nil, fmt.Errorf("x expand short url: %w", err)
		}
		targetURL = resp.FinalURL
		tweetID = extractXTweetID(targetURL)
	}
	if tweetID == "" {
		return nil, errors.New("x: failed to extract tweet status id")
	}

	apiURL := fmt.Sprintf("https://api.fxtwitter.com/i/status/%s", tweetID)
	resp, err := fetcher.Fetch(ctx, FetchRequest{
		URL: apiURL,
		Headers: map[string]string{
			"Accept": "application/json",
		},
		FollowRedirects: true,
		TLSProfile:      "chrome",
	})
	if err != nil {
		return nil, fmt.Errorf("x fxtwitter api: %w", err)
	}
	if resp.StatusCode == 404 {
		return nil, fmt.Errorf("%w: x tweet not found (404)", ErrNotFound)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("x fxtwitter status %d", resp.StatusCode)
	}

	var parsed fxTweetResp
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("x decode fxtwitter json: %w", err)
	}
	if parsed.Tweet.Media == nil {
		return nil, errors.New("x: tweet contains no media")
	}

	var assets []ParsedAsset
	var cover string
	var duration int64
	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO

	for i, v := range parsed.Tweet.Media.Videos {
		if v.URL == "" {
			continue
		}
		if cover == "" {
			cover = v.ThumbnailURL
		}
		if duration == 0 && v.Duration > 0 {
			duration = int64(v.Duration)
		}
		label := fmt.Sprintf("Video %d", i+1)
		if v.Height > 0 {
			label = fmt.Sprintf("%dp MP4", v.Height)
		}
		assets = append(assets, ParsedAsset{
			ID:          fmt.Sprintf("video-%d", i),
			Label:       label,
			MimeType:    "video/mp4",
			Extension:   "mp4",
			DirectURL:   v.URL,
			PreferProxy: true,
		})
	}

	if len(assets) == 0 {
		kind = mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
		for i, p := range parsed.Tweet.Media.Photos {
			if p.URL == "" {
				continue
			}
			if cover == "" {
				cover = p.URL
			}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("photo-%d", i),
				Label:       fmt.Sprintf("图片 %d", i+1),
				MimeType:    "image/jpeg",
				Extension:   "jpg",
				DirectURL:   p.URL,
				IsImage:     true,
				PreferProxy: false,
			})
		}
	}

	if len(assets) == 0 {
		return nil, errors.New("x: no downloadable media found in tweet")
	}

	title := strings.TrimSpace(parsed.Tweet.Text)
	if title == "" {
		title = "X Status " + tweetID
	}
	author := parsed.Tweet.Author.Name
	if parsed.Tweet.Author.ScreenName != "" {
		author = fmt.Sprintf("%s (@%s)", author, parsed.Tweet.Author.ScreenName)
	}

	return &ParsedMedia{
		Platform:        "x",
		NormalizedURL:   fmt.Sprintf("https://x.com/i/status/%s", tweetID),
		Title:           title,
		Author:          strings.TrimSpace(author),
		CoverURL:        cover,
		DurationSeconds: duration,
		Kind:            kind,
		Assets:          assets,
	}, nil
}

func extractXTweetID(u string) string {
	if m := xStatusRe.FindStringSubmatch(u); len(m) == 2 {
		return m[1]
	}
	return ""
}
