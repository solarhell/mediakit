package gateway

import (
	"context"
	"testing"

	"connectrpc.com/connect/v2"
	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
	"github.com/solarhell/mediakit/backend/internal/platform"
	"github.com/solarhell/mediakit/backend/internal/store"
)

type stubHealth map[string]bool

func (h stubHealth) IsHealthy(name string) bool {
	ok, exists := h[name]
	if !exists {
		return true
	}
	return ok
}

type dummyLocalNode struct {
	mediakitv1connect.UnimplementedNodeServiceHandler
}

func (dummyLocalNode) ExtractDlp(
	_ context.Context,
	_ *connect.Request[mediakitv1.ExtractDlpRequest],
) (*connect.Response[mediakitv1.ExtractDlpResponse], error) {
	return connect.NewResponse(&mediakitv1.ExtractDlpResponse{
		Title: "from-local-overseas",
		Formats: []*mediakitv1.DlpFormat{
			{FormatId: "1", Url: "https://cdn.example.com/v.mp4", Ext: "mp4", HasVideo: true, HasAudio: true},
		},
	}), nil
}

type failRemoteClient struct {
	mediakitv1connect.NodeServiceClient
	called int
}

func (f *failRemoteClient) ExtractDlp(
	_ context.Context,
	_ *connect.Request[mediakitv1.ExtractDlpRequest],
) (*connect.Response[mediakitv1.ExtractDlpResponse], error) {
	f.called++
	return nil, connect.NewError(connect.CodeUnavailable, nil)
}

func TestPlanCandidatesRegionAffinity(t *testing.T) {
	svc := NewService(Config{
		LocalNode:   dummyLocalNode{},
		LocalNodeID: "wolo-jakarta",
		LocalRegion: "overseas-jakarta",
		Nodes: []RegionalNode{
			{Name: "cn-shanghai", Region: "cn-cloud-shanghai"},
			{Name: "cn-lab", Region: "cn-residential-nanjing"},
			{Name: "hk-proxy", Region: "overseas-hk"},
		},
	})

	// 1. Generic overseas platform: local overseas node wins over remote overseas, CN nodes last.
	overseas := svc.planCandidates(platform.Spec{ID: "generic", DefaultRegion: "overseas"})
	gotOverseas := []string{overseas[0].name, overseas[1].name, overseas[2].name, overseas[3].name}
	wantOverseas := []string{"wolo-jakarta", "hk-proxy", "cn-shanghai", "cn-lab"}
	for i := range wantOverseas {
		if gotOverseas[i] != wantOverseas[i] {
			t.Fatalf("overseas order mismatch: got %v, want %v", gotOverseas, wantOverseas)
		}
	}

	// 1b. GFW-blocked overseas platform: never dispatch to cn-* nodes.
	yt := svc.planCandidates(platform.Spec{ID: "youtube", DefaultRegion: "overseas"})
	if len(yt) != 2 || yt[0].name != "wolo-jakarta" || yt[1].name != "hk-proxy" {
		t.Fatalf("youtube should exclude cn-* nodes, got %+v", yt)
	}

	// 2. CN residential platform: exact cn-residential -> cn-cloud same geo family -> overseas fallback.
	cn := svc.planCandidates(platform.Spec{ID: "bilibili", DefaultRegion: "cn-residential"})
	gotCN := []string{cn[0].name, cn[1].name, cn[2].name, cn[3].name}
	wantCN := []string{"cn-lab", "cn-shanghai", "wolo-jakarta", "hk-proxy"}
	for i := range wantCN {
		if gotCN[i] != wantCN[i] {
			t.Fatalf("cn-residential order mismatch: got %v, want %v", gotCN, wantCN)
		}
	}
}

func TestLabCompleteOutageGracefulFallback(t *testing.T) {
	labClient := &failRemoteClient{}
	svc := NewService(Config{
		LocalNode:     dummyLocalNode{},
		LocalNodeID:   "wolo-jakarta",
		LocalRegion:   "overseas",
		HealthChecker: stubHealth{"cn-lab": false}, // Simulate lab completely down
		Nodes: []RegionalNode{
			{Name: "cn-lab", Region: "cn-residential", Client: labClient},
		},
	})

	// Even when lab is marked unhealthy, gateway skips cn-lab (0 calls) and falls back cleanly to local node.
	resp, err := svc.Parse(context.Background(), connect.NewRequest(&mediakitv1.ParseRequest{
		RawInput: "https://example.com/some-video",
	}))
	if err != nil {
		t.Fatalf("expected graceful fallback when lab is down, got error: %v", err)
	}
	if labClient.called != 0 {
		t.Fatalf("expected unhealthy cn-lab to be skipped immediately, got %d calls", labClient.called)
	}
	if resp.Msg.GetResolvedBy() != "yt_dlp:wolo-jakarta" {
		t.Fatalf("expected fallback to wolo-jakarta, got %s", resp.Msg.GetResolvedBy())
	}
}

func TestParseAndGetMediaRoundTrip(t *testing.T) {
	st, err := store.Open(":memory:", nil)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc := NewService(Config{
		LocalNode:   dummyLocalNode{},
		LocalNodeID: "wolo-jakarta",
		LocalRegion: "overseas",
		Store:       st,
	})

	parsed, err := svc.Parse(context.Background(), connect.NewRequest(&mediakitv1.ParseRequest{
		RawInput: "https://example.com/clip/42",
	}))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	shortID := parsed.Msg.GetShortId()
	if len(shortID) != 10 {
		t.Fatalf("expected 10-char short_id, got %q", shortID)
	}

	loaded, err := svc.GetMedia(context.Background(), connect.NewRequest(&mediakitv1.GetMediaRequest{
		ShortId: shortID,
	}))
	if err != nil {
		t.Fatalf("GetMedia failed: %v", err)
	}
	if loaded.Msg.GetShortId() != shortID || loaded.Msg.GetTitle() != "from-local-overseas" {
		t.Fatalf("unexpected GetMedia response: %+v", loaded.Msg)
	}
	if loaded.Header().Get("X-Mediakit-Cache") != "HIT" {
		t.Fatalf("expected GetMedia to hit gateway cache, got %q", loaded.Header().Get("X-Mediakit-Cache"))
	}

	if _, err := svc.GetMedia(context.Background(), connect.NewRequest(&mediakitv1.GetMediaRequest{
		ShortId: "doesnotexist",
	})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("expected NotFound for unknown short_id, got %v", err)
	}
}
