package platform

import (
	"net/url"
	"regexp"
	"strings"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

var urlPattern = regexp.MustCompile(`https?://[^\s"'<>()]+`)

// Spec defines routing and proxy defaults for a supported platform.
type Spec struct {
	ID             string
	DisplayName    string
	DefaultRegion  string // "cn-residential" or "overseas"
	PreferProxy    bool   // true when browser downloads usually fail without Referer/CORS proxy
	SupportsAudio  bool
	SupportsImages bool
	Hosts          []string
}

var Registry = []Spec{
	{
		ID:            "bilibili",
		DisplayName:   "Bilibili",
		DefaultRegion: "cn-residential",
		PreferProxy:   true,
		SupportsAudio: true,
		Hosts:         []string{"bilibili.com", "b23.tv"},
	},
	{
		ID:            "douyin",
		DisplayName:   "Douyin",
		DefaultRegion: "cn-residential",
		PreferProxy:   true,
		SupportsAudio: true,
		Hosts:         []string{"douyin.com", "v.douyin.com", "iesdouyin.com"},
	},
	{
		ID:             "xiaohongshu",
		DisplayName:    "Xiaohongshu",
		DefaultRegion:  "cn-residential",
		PreferProxy:    true,
		SupportsImages: true,
		Hosts:          []string{"xiaohongshu.com", "xhslink.com", "xhslink.cn"},
	},
	{
		ID:            "kuaishou",
		DisplayName:   "Kuaishou",
		DefaultRegion: "cn-residential",
		PreferProxy:   true,
		SupportsAudio: true,
		Hosts:         []string{"kuaishou.com", "v.kuaishou.com"},
	},
	{
		ID:             "weibo",
		DisplayName:    "Weibo",
		DefaultRegion:  "cn-residential",
		PreferProxy:    true,
		SupportsImages: true,
		Hosts:          []string{"weibo.com", "weibo.cn", "m.weibo.cn", "mapp.api.weibo.cn", "t.cn"},
	},
	{
		ID:             "wechat",
		DisplayName:    "WeChat",
		DefaultRegion:  "cn-residential",
		PreferProxy:    true,
		SupportsImages: true,
		Hosts:          []string{"mp.weixin.qq.com"},
	},
	{
		ID:            "youtube",
		DisplayName:   "YouTube",
		DefaultRegion: "overseas",
		PreferProxy:   true,
		SupportsAudio: true,
		Hosts:         []string{"youtube.com", "youtu.be", "music.youtube.com"},
	},
	{
		ID:            "tiktok",
		DisplayName:   "TikTok",
		DefaultRegion: "overseas",
		PreferProxy:   true,
		SupportsAudio: true,
		Hosts:         []string{"tiktok.com", "vm.tiktok.com", "vt.tiktok.com"},
	},
	{
		ID:             "x",
		DisplayName:    "X / Twitter",
		DefaultRegion:  "overseas",
		PreferProxy:    true,
		SupportsImages: true,
		Hosts:          []string{"x.com", "twitter.com", "t.co"},
	},
	{
		ID:             "instagram",
		DisplayName:    "Instagram",
		DefaultRegion:  "overseas",
		PreferProxy:    true,
		SupportsImages: true,
		Hosts:          []string{"instagram.com", "instagr.am"},
	},
	{
		ID:             "threads",
		DisplayName:    "Threads",
		DefaultRegion:  "overseas",
		PreferProxy:    true,
		SupportsImages: true,
		Hosts:          []string{"threads.net", "threads.com"},
	},
	{
		ID:             "telegram",
		DisplayName:    "Telegram",
		DefaultRegion:  "overseas",
		PreferProxy:    true,
		SupportsImages: true,
		Hosts:          []string{"t.me", "telegram.me"},
	},
	{
		ID:            "generic",
		DisplayName:   "More Platforms",
		DefaultRegion: "overseas",
		PreferProxy:   true,
		SupportsAudio: true,
	},
}

// ExtractURL pulls the first HTTP(S) URL from raw input or share copy.
func ExtractURL(raw string) (string, bool) {
	match := urlPattern.FindString(strings.TrimSpace(raw))
	if match == "" {
		return "", false
	}
	match = strings.TrimRight(match, ".,;:!?)]}，。；：！？】》")
	u, err := url.Parse(match)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return u.String(), true
}

// Detect returns the matching platform Spec, falling back to "generic".
func Detect(rawURL string) Spec {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Registry[len(Registry)-1]
	}
	host := strings.ToLower(u.Hostname())
	for _, spec := range Registry {
		for _, candidate := range spec.Hosts {
			if host == candidate || strings.HasSuffix(host, "."+candidate) {
				return spec
			}
		}
	}
	return Registry[len(Registry)-1]
}

// ListProto converts the registry into ConnectRPC PlatformInfo messages.
func ListProto() []*mediakitv1.PlatformInfo {
	out := make([]*mediakitv1.PlatformInfo, 0, len(Registry))
	for _, s := range Registry {
		out = append(out, &mediakitv1.PlatformInfo{
			Id:             s.ID,
			DisplayName:    s.DisplayName,
			DefaultRegion:  s.DefaultRegion,
			SupportsAudio:  s.SupportsAudio,
			SupportsImages: s.SupportsImages,
		})
	}
	return out
}
