package parsers

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"strings"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

var (
	threadsTitleRe      = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	threadsBodyRe       = regexp.MustCompile(`(?is)<span class="BodyTextContainer">(.*?)</span>\s*</span>`)
	threadsAuthorRe     = regexp.MustCompile(`(?is)<div class="NameContainer">.*?<span>([^<]+)</span>`)
	threadsSourceRe     = regexp.MustCompile(`(?i)<source[^>]+src=["']([^"']+)["']`)
	threadsImgRe        = regexp.MustCompile(`(?i)<img[^>]+src=["']([^"']+)["']`)
	threadsAvatarRe     = regexp.MustCompile(`(?i)/t51\.82787-19/`)
	threadsBotHeaders   = map[string]string{
		"User-Agent":      "facebookexternalhit/1.1",
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "en-US,en;q=0.9",
		"Referer":         "https://www.threads.com/",
	}
	threadsAssetHeaders = map[string]string{
		"Referer": "https://www.threads.com/",
	}
)

func parseThreads(ctx context.Context, rawURL string, fetcher Fetcher) (*ParsedMedia, error) {
	baseURL := strings.TrimRight(strings.Split(strings.Split(strings.TrimSpace(rawURL), "?")[0], "#")[0], "/")
	embedURL := baseURL + "/embed"

	pageResp, pageErr := fetcher.Fetch(ctx, FetchRequest{
		URL:             rawURL,
		Headers:         threadsBotHeaders,
		FollowRedirects: true,
		TLSProfile:      "chrome",
	})
	embedResp, embedErr := fetcher.Fetch(ctx, FetchRequest{
		URL:             embedURL,
		Headers:         threadsBotHeaders,
		FollowRedirects: true,
		TLSProfile:      "chrome",
	})
	if pageErr != nil && embedErr != nil {
		return nil, fmt.Errorf("threads fetch failed: %w", pageErr)
	}
	if pageErr == nil && pageResp.StatusCode == 404 && (embedErr != nil || embedResp.StatusCode == 404) {
		return nil, fmt.Errorf("%w: threads post not found (404)", ErrNotFound)
	}

	var pageHTML, embedHTML string
	if pageErr == nil && pageResp.StatusCode == 200 {
		pageHTML = string(pageResp.Body)
	}
	if embedErr == nil && embedResp.StatusCode == 200 {
		embedHTML = string(embedResp.Body)
	}

	return parseThreadsHTML(baseURL, pageHTML, embedHTML)
}

func parseThreadsHTML(normalizedURL, pageHTML, embedHTML string) (*ParsedMedia, error) {
	cover := decodeThreadsURL(extractHTMLMeta(pageHTML, "og:image"))
	mediaHTML := extractThreadsMediaSection(embedHTML)

	var assets []ParsedAsset
	kind := mediakitv1.MediaKind_MEDIA_KIND_VIDEO

	if vm := threadsSourceRe.FindStringSubmatch(mediaHTML); len(vm) >= 2 {
		videoURL := decodeThreadsURL(vm[1])
		if videoURL != "" {
			assets = append(assets, ParsedAsset{
				ID:          "video-0",
				Label:       "原画 MP4",
				MimeType:    "video/mp4",
				Extension:   "mp4",
				DirectURL:   videoURL,
				Headers:     threadsAssetHeaders,
				PreferProxy: true,
			})
		}
	}

	if len(assets) == 0 {
		seen := make(map[string]struct{})
		addImg := func(raw string) {
			u := decodeThreadsURL(raw)
			if u == "" || threadsAvatarRe.MatchString(u) {
				return
			}
			if _, ok := seen[u]; ok {
				return
			}
			seen[u] = struct{}{}
			assets = append(assets, ParsedAsset{
				ID:          fmt.Sprintf("img-%d", len(assets)),
				Label:       fmt.Sprintf("图片 %d", len(assets)+1),
				MimeType:    "image/jpeg",
				Extension:   "jpg",
				DirectURL:   u,
				Headers:     threadsAssetHeaders,
				IsImage:     true,
				PreferProxy: true,
			})
		}
		if cover != "" {
			addImg(cover)
		}
		for _, im := range threadsImgRe.FindAllStringSubmatch(mediaHTML, -1) {
			if len(im) >= 2 {
				addImg(im[1])
			}
		}
		if len(assets) > 0 {
			kind = mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY
			if cover == "" {
				cover = assets[0].DirectURL
			}
		}
	}

	if len(assets) == 0 {
		return nil, fmt.Errorf("%w: threads post has no downloadable media", ErrNotFound)
	}

	author := ""
	if am := threadsAuthorRe.FindStringSubmatch(embedHTML); len(am) >= 2 {
		author = strings.TrimSpace(html.UnescapeString(am[1]))
	}

	title := ""
	if bm := threadsBodyRe.FindStringSubmatch(embedHTML); len(bm) >= 2 {
		title = stripHTMLTags(bm[1])
	}
	if title == "" {
		title = extractHTMLMeta(pageHTML, "og:description")
	}
	if title == "" {
		if tm := threadsTitleRe.FindStringSubmatch(pageHTML); len(tm) >= 2 {
			candidate := strings.TrimSpace(html.UnescapeString(tm[1]))
			if candidate != "" && !strings.EqualFold(candidate, "Threads") {
				title = candidate
			}
		}
	}
	if title == "" {
		if author != "" {
			title = author + " - Threads"
		} else {
			title = "Threads Post"
		}
	}

	return &ParsedMedia{
		Platform:      "threads",
		NormalizedURL: normalizedURL,
		Title:         title,
		Author:        author,
		CoverURL:      cover,
		CoverHeaders:  threadsAssetHeaders,
		Kind:          kind,
		Assets:        assets,
	}, nil
}

func extractThreadsMediaSection(embedHTML string) string {
	for _, marker := range []string{"SoloMediaContainer", "CarouselMediaContainer"} {
		idx := strings.Index(embedHTML, marker)
		if idx < 0 {
			continue
		}
		end := len(embedHTML)
		for _, stop := range []string{"SocialContextContainer", "FooterContainer", "ActionBarContainer"} {
			if s := strings.Index(embedHTML[idx:], stop); s > 0 && idx+s < end {
				end = idx + s
			}
		}
		return embedHTML[idx:end]
	}
	return embedHTML
}

func decodeThreadsURL(raw string) string {
	u := strings.TrimSpace(html.UnescapeString(raw))
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	return upgradeHTTPS(u)
}

func extractHTMLMeta(pageHTML, prop string) string {
	if pageHTML == "" {
		return ""
	}
	quoted := regexp.QuoteMeta(prop)
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?i)<meta[^>]+(?:property|name)=["']` + quoted + `["'][^>]+content=["']([^"']+)["']`),
		regexp.MustCompile(`(?i)<meta[^>]+content=["']([^"']+)["'][^>]+(?:property|name)=["']` + quoted + `["']`),
	}
	for _, re := range patterns {
		if m := re.FindStringSubmatch(pageHTML); len(m) >= 2 {
			return strings.TrimSpace(html.UnescapeString(m[1]))
		}
	}
	return ""
}
