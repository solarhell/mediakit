package parsers

import (
	"context"
	"strings"
	"testing"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
)

type stubFetcher struct {
	handler func(req FetchRequest) (*FetchResponse, error)
}

func (s stubFetcher) Fetch(_ context.Context, req FetchRequest) (*FetchResponse, error) {
	return s.handler(req)
}

func TestParseBilibili(t *testing.T) {
	fetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		switch {
		case strings.Contains(req.URL, "/x/web-interface/view"):
			return &FetchResponse{
				StatusCode: 200,
				FinalURL:   req.URL,
				Body: []byte(`{
					"code": 0,
					"data": {
						"bvid": "BV1xx411c7mD",
						"title": "Test Bilibili Video",
						"pic": "http://i0.hdslb.com/cover.jpg",
						"duration": 120,
						"cid": 99999,
						"owner": {"name": "UP主"},
						"pages": [{"cid": 99999, "page": 1, "part": "P1", "duration": 120}]
					}
				}`),
			}, nil
		case strings.Contains(req.URL, "/x/player/playurl"):
			return &FetchResponse{
				StatusCode: 200,
				FinalURL:   req.URL,
				Body: []byte(`{
					"code": 0,
					"data": {
						"quality": 80,
						"durl": [{"url": "https://upos.bilivideo.com/demo.mp4", "size": 10485760}]
					}
				}`),
			}, nil
		default:
			t.Fatalf("unexpected url: %s", req.URL)
			return nil, nil
		}
	}}

	got, err := Parse(context.Background(), "bilibili", "https://www.bilibili.com/video/BV1xx411c7mD/", fetcher)
	if err != nil {
		t.Fatalf("Parse bilibili failed: %v", err)
	}
	if got.Title != "Test Bilibili Video" || got.CoverURL != "https://i0.hdslb.com/cover.jpg" {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	if len(got.Assets) != 1 || got.Assets[0].Label != "1080p" || !got.Assets[0].PreferProxy {
		t.Fatalf("unexpected assets: %+v", got.Assets)
	}
}

func TestParseDouyin(t *testing.T) {
	fetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		if strings.Contains(req.URL, "v.douyin.com") {
			return &FetchResponse{
				StatusCode: 200,
				FinalURL:   "https://www.douyin.com/video/7300000000000000001",
			}, nil
		}
		html := `<html><script>window._ROUTER_DATA = {"loaderData":{"video_(id)/page":{"videoInfoRes":{"item_list":[{"desc":"抖音测试视频","duration":15000,"author":{"nickname":"创作者"},"video":{"play_addr":{"uri":"v0200fg10000demo","url_list":["https://aweme.snssdk.com/aweme/v1/playwm/?video_id=v0200fg10000demo"]},"cover":{"url_list":["https://p3.douyinpic.com/cover.jpg"]}},"music":{"play_url":{"url_list":["https://sf3.douyin.com/bgm.mp3"]}}}]}}}}</script></html>`
		return &FetchResponse{
			StatusCode: 200,
			FinalURL:   req.URL,
			Body:       []byte(html),
		}, nil
	}}

	got, err := Parse(context.Background(), "douyin", "https://v.douyin.com/iTest123/", fetcher)
	if err != nil {
		t.Fatalf("Parse douyin failed: %v", err)
	}
	if got.Platform != "douyin" || got.Title != "抖音测试视频" || got.DurationSeconds != 15 {
		t.Fatalf("unexpected douyin metadata: %+v", got)
	}
	if len(got.Assets) != 2 || !strings.Contains(got.Assets[0].DirectURL, "/play/") {
		t.Fatalf("expected watermark-free /play/ video + bgm audio, got %+v", got.Assets)
	}
}

func TestParseDouyinImageNote(t *testing.T) {
	noteHTML := `<html><script>window._ROUTER_DATA = {"loaderData":{"note_(id)/page":{"videoInfoRes":{"item_list":[{"desc":"抖音图文作品","author":{"nickname":"摄影师"},"images":[{"url_list":["https://p3.douyinpic.com/1.jpg"]},{"url_list":["https://p3.douyinpic.com/2.jpg"]}]}]}}}}</script></html>`
	fetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		return &FetchResponse{
			StatusCode: 200,
			FinalURL:   "https://www.iesdouyin.com/share/note/7452373501928803643/",
			Body:       []byte(noteHTML),
		}, nil
	}}

	got, err := Parse(context.Background(), "douyin", "https://v.douyin.com/_1XQSNheZvg/", fetcher)
	if err != nil {
		t.Fatalf("Parse douyin image note failed: %v", err)
	}
	if got.Kind != mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY || len(got.Assets) != 2 {
		t.Fatalf("expected 2 image assets, got %+v", got)
	}
}

func TestParseXiaohongshuImageAndVideo(t *testing.T) {
	imgHTML := `<html><script>window.__INITIAL_STATE__={"note":{"noteDetailMap":{"n1":{"note":{"noteId":"n1","type":"normal","title":"图文笔记","desc":"正文","extra":undefined,"user":{"nickname":"博主"},"imageList":[{"urlDefault":"http://sns-webpic.xhscdn.com/1.webp"},{"urlDefault":"http://sns-webpic.xhscdn.com/2.webp"}]}}}}}</script></html>`
	imgFetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		if req.TLSProfile != "safari_ios" {
			t.Fatalf("expected safari_ios tls profile for xhs, got %s", req.TLSProfile)
		}
		return &FetchResponse{StatusCode: 200, FinalURL: req.URL, Body: []byte(imgHTML)}, nil
	}}

	gotImg, err := Parse(context.Background(), "xiaohongshu", "https://www.xiaohongshu.com/explore/n1", imgFetcher)
	if err != nil {
		t.Fatalf("Parse xhs image failed: %v", err)
	}
	if gotImg.Kind != mediakitv1.MediaKind_MEDIA_KIND_IMAGE_GALLERY || len(gotImg.Assets) != 2 {
		t.Fatalf("expected 2 image assets, got %+v", gotImg)
	}

	vidHTML := `<html><script>window.__INITIAL_STATE__={"note":{"noteDetailMap":{"n2":{"note":{"noteId":"n2","type":"video","title":"视频笔记","user":{"nickname":"博主"},"imageList":[{"urlDefault":"http://sns-webpic.xhscdn.com/c.webp"}],"video":{"capa":{"duration":42},"media":{"stream":{"h264":[{"masterUrl":"http://sns-video.xhscdn.com/v.mp4","height":1080}]}}}}}}}}</script></html>`
	vidFetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		return &FetchResponse{StatusCode: 200, FinalURL: req.URL, Body: []byte(vidHTML)}, nil
	}}

	gotVid, err := Parse(context.Background(), "xiaohongshu", "https://www.xiaohongshu.com/explore/n2", vidFetcher)
	if err != nil {
		t.Fatalf("Parse xhs video failed: %v", err)
	}
	if gotVid.Kind != mediakitv1.MediaKind_MEDIA_KIND_VIDEO || len(gotVid.Assets) != 1 || gotVid.Assets[0].DirectURL != "https://sns-video.xhscdn.com/v.mp4" {
		t.Fatalf("unexpected xhs video: %+v", gotVid)
	}
}

func TestParseX(t *testing.T) {
	fetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		if !strings.Contains(req.URL, "api.fxtwitter.com/i/status/1890000000000000001") {
			t.Fatalf("unexpected fxtwitter url: %s", req.URL)
		}
		return &FetchResponse{
			StatusCode: 200,
			FinalURL:   req.URL,
			Body: []byte(`{
				"code": 200,
				"tweet": {
					"id": "1890000000000000001",
					"text": "Hello from X",
					"author": {"name": "Alice", "screen_name": "alice"},
					"media": {
						"videos": [{"url": "https://video.twimg.com/ext_tw_video/demo.mp4", "thumbnail_url": "https://pbs.twimg.com/thumb.jpg", "duration": 12.5, "height": 1080}]
					}
				}
			}`),
		}, nil
	}}

	got, err := Parse(context.Background(), "x", "https://x.com/alice/status/1890000000000000001", fetcher)
	if err != nil {
		t.Fatalf("Parse x failed: %v", err)
	}
	if got.Platform != "x" || got.Title != "Hello from X" || len(got.Assets) != 1 || got.Assets[0].Label != "1080p MP4" {
		t.Fatalf("unexpected x result: %+v", got)
	}
}

func TestParseWechatArticle(t *testing.T) {
	articleHTML := `<html><head><meta property="og:title" content="测试公众号文章"/><meta name="author" content="作者A"/><meta property="og:image" content="http://mmbiz.qpic.cn/cover/0"/></head><body><img data-src="https://mmbiz.qpic.cn/mmbiz_png/abc/640?wx_fmt=png"/><img data-src="https://mmbiz.qpic.cn/mmbiz_jpg/def/640?wx_fmt=jpeg"/></body></html>`
	fetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		return &FetchResponse{StatusCode: 200, FinalURL: req.URL, Body: []byte(articleHTML)}, nil
	}}

	got, err := Parse(context.Background(), "wechat", "https://mp.weixin.qq.com/s/demo", fetcher)
	if err != nil {
		t.Fatalf("Parse wechat failed: %v", err)
	}
	if got.Title != "测试公众号文章" || got.Author != "作者A" || len(got.Assets) != 2 {
		t.Fatalf("unexpected wechat result: %+v", got)
	}
}

func TestParseWeiboVideo(t *testing.T) {
	fetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		if strings.Contains(req.URL, "m.weibo.cn/statuses/show") {
			return &FetchResponse{
				StatusCode: 200,
				FinalURL:   req.URL,
				Body: []byte(`{"ok":1,"data":{"id":"5001","raw_text":"微博测试视频","user":{"screen_name":"大V"},"page_info":{"page_pic":{"url":"http://wx1.sinaimg.cn/c.jpg"},"media_info":{"stream_url_hd":"http://f.video.weibocdn.com/hd.mp4","duration":18.5}}}}`),
			}, nil
		}
		t.Fatalf("unexpected weibo url: %s", req.URL)
		return nil, nil
	}}

	got, err := Parse(context.Background(), "weibo", "https://m.weibo.cn/detail/5001", fetcher)
	if err != nil {
		t.Fatalf("Parse weibo failed: %v", err)
	}
	if got.Platform != "weibo" || got.Title != "微博测试视频" || len(got.Assets) != 1 || got.Assets[0].DirectURL != "https://f.video.weibocdn.com/hd.mp4" {
		t.Fatalf("unexpected weibo result: %+v", got)
	}
}

func TestParseWeiboVisitorFlow(t *testing.T) {
	fetcher := stubFetcher{handler: func(req FetchRequest) (*FetchResponse, error) {
		switch {
		case strings.Contains(req.URL, "mapp.api.weibo.cn/fx/"):
			return &FetchResponse{
				StatusCode: 200,
				FinalURL:   "https://visitor.passport.weibo.cn/visitor/visitor?entry=sinawap&a=enter&url=https%3A%2F%2Fm.weibo.cn%2Fstatus%2F5284123792902355",
				Body:       []byte("<html>visitor</html>"),
			}, nil
		case strings.Contains(req.URL, "visitor/genvisitor2"):
			if req.Method != "POST" || len(req.Body) == 0 {
				t.Fatalf("expected POST with form body, got method=%s len=%d", req.Method, len(req.Body))
			}
			return &FetchResponse{
				StatusCode: 200,
				FinalURL:   req.URL,
				Body:       []byte(`window.visitor_gray_callback && visitor_gray_callback({"retcode":20000000,"msg":"succ","data":{"sub":"_2AkSubToken","subp":"0033SubpToken"}});`),
			}, nil
		case strings.Contains(req.URL, "m.weibo.cn/statuses/show?id=5284123792902355"):
			if !strings.Contains(req.Headers["Cookie"], "SUB=_2AkSubToken") {
				t.Fatalf("missing visitor cookie header: %+v", req.Headers)
			}
			return &FetchResponse{
				StatusCode: 200,
				FinalURL:   req.URL,
				Body:       []byte(`{"ok":1,"data":{"id":"5284123792902355","text":"微博分享视频","user":{"screen_name":"测试号"},"page_info":{"page_pic":{"url":"http://wx1.sinaimg.cn/c.jpg"},"urls":{"mp4_ld_mp4":"http://f.video.weibocdn.com/ld.mp4","mp4_720p_mp4":"http://f.video.weibocdn.com/720.mp4"}}}}`),
			}, nil
		default:
			t.Fatalf("unexpected weibo url: %s", req.URL)
			return nil, nil
		}
	}}

	got, err := Parse(context.Background(), "weibo", "https://mapp.api.weibo.cn/fx/demo.html", fetcher)
	if err != nil {
		t.Fatalf("Parse weibo visitor flow failed: %v", err)
	}
	if got.Assets[0].DirectURL != "https://f.video.weibocdn.com/720.mp4" || got.Assets[0].Label != "720p MP4" {
		t.Fatalf("expected 720p url, got: %+v", got.Assets[0])
	}
}

func TestPickBestBiliCDN(t *testing.T) {
	got := pickBestBiliCDN(
		"https://xy122x189x46x72xy.mcdn.bilivideo.cn:8082/v1/resource/audio.m4s",
		[]string{
			"https://upos-sz-mirrorcos.bilivideo.com/upgcxcode/audio.m4s",
			"https://cn-jsnj-cu-01-02.bilivideo.com/upgcxcode/audio.m4s",
		},
	)
	if !strings.Contains(got, "upos-sz-mirrorcos.bilivideo.com") {
		t.Fatalf("expected upos mirror, got %s", got)
	}
}
