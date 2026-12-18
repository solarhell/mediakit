package platform

import "testing"

func TestExtractAndDetect(t *testing.T) {
	raw := "快来看这个视频 https://www.bilibili.com/video/BV1xx411c7mD/ 太棒了！"
	u, ok := ExtractURL(raw)
	if !ok {
		t.Fatalf("expected URL to be extracted from %q", raw)
	}
	if u != "https://www.bilibili.com/video/BV1xx411c7mD/" {
		t.Fatalf("unexpected URL: %s", u)
	}
	spec := Detect(u)
	if spec.ID != "bilibili" || spec.DefaultRegion != "cn-residential" {
		t.Fatalf("unexpected spec: %+v", spec)
	}

	yt := Detect("https://youtu.be/dQw4w9WgXcQ")
	if yt.ID != "youtube" || yt.DefaultRegion != "overseas" {
		t.Fatalf("unexpected youtube spec: %+v", yt)
	}
}
