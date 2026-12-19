package gateway

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
	"github.com/solarhell/mediakit/backend/internal/platform"
	"github.com/solarhell/mediakit/backend/internal/ratelimit"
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
	_ *mediakitv1.ExtractDlpRequest,
) (*mediakitv1.ExtractDlpResponse, error) {
	return &mediakitv1.ExtractDlpResponse{
		Title: "from-local-overseas",
		Formats: []*mediakitv1.DlpFormat{
			{FormatId: "1", Url: "https://cdn.example.com/v.mp4", Ext: "mp4", HasVideo: true, HasAudio: true},
		},
	}, nil
}

type failRemoteClient struct {
	mediakitv1connect.NodeServiceClient
	called int
}

func (f *failRemoteClient) ExtractDlp(
	_ context.Context,
	_ *mediakitv1.ExtractDlpRequest,
) (*mediakitv1.ExtractDlpResponse, error) {
	f.called++
	return nil, connect.NewError(connect.CodeUnavailable, "unavailable")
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
	resp, err := svc.Parse(context.Background(), &mediakitv1.ParseRequest{
		RawInput: "https://example.com/some-video",
	})
	if err != nil {
		t.Fatalf("expected graceful fallback when lab is down, got error: %v", err)
	}
	if labClient.called != 0 {
		t.Fatalf("expected unhealthy cn-lab to be skipped immediately, got %d calls", labClient.called)
	}
	if resp.GetResolvedBy() != "yt_dlp:wolo-jakarta" {
		t.Fatalf("expected fallback to wolo-jakarta, got %s", resp.GetResolvedBy())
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

	parsed, err := svc.Parse(context.Background(), &mediakitv1.ParseRequest{
		RawInput: "https://example.com/clip/42",
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	shortID := parsed.GetShortId()
	if len(shortID) != 10 {
		t.Fatalf("expected 10-char short_id, got %q", shortID)
	}

	loaded, err := svc.GetMedia(context.Background(), &mediakitv1.GetMediaRequest{
		ShortId: shortID,
	})
	if err != nil {
		t.Fatalf("GetMedia failed: %v", err)
	}
	if loaded.GetShortId() != shortID || loaded.GetTitle() != "from-local-overseas" {
		t.Fatalf("unexpected GetMedia response: %+v", loaded)
	}
	if svc.CacheStats().Hits < 1 {
		t.Fatalf("expected GetMedia to hit gateway cache, got stats %+v", svc.CacheStats())
	}

	if _, err := svc.GetMedia(context.Background(), &mediakitv1.GetMediaRequest{
		ShortId: "doesnotexist",
	}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("expected NotFound for unknown short_id, got %v", err)
	}
}

func solvePowTest(challenge string) string {
	parts := strings.Split(challenge, ".")
	salt := parts[0]
	bits, _ := strconv.Atoi(parts[2])
	fullBytes := bits / 8
	remBits := bits % 8
	for n := 0; ; n++ {
		ns := strconv.Itoa(n)
		sum := sha256.Sum256([]byte(salt + ":" + ns))
		ok := true
		for i := 0; i < fullBytes; i++ {
			if sum[i] != 0 {
				ok = false
				break
			}
		}
		if ok && remBits > 0 && (sum[fullBytes]&byte(0xFF<<(8-remBits))) != 0 {
			ok = false
		}
		if ok {
			return challenge + "." + ns
		}
	}
}

func TestAntiAbuseEndToEnd(t *testing.T) {
	guard := ratelimit.NewGuard(ratelimit.Config{
		APIKeys:           []string{"internal-key-1"},
		AllowedOrigins:    []string{"https://mediakit.example.com"},
		GeneralPerMin:     30,
		MissPerMin:        5,
		MissPerHour:       10,
		MaxInflightPerIP:  2,
		MaxGlobalUpstream: 4,
		PowSecret:         "e2e-pow-secret",
		PowThreshold10Min: 2,
		PowBaseDifficulty: 12,
	})
	svc := NewService(Config{
		LocalNode:   dummyLocalNode{},
		LocalNodeID: "wolo-jakarta",
		LocalRegion: "overseas",
		Guard:       guard,
	})

	srv := connect.NewServer(guard.NewServerInterceptor(mediakitv1connect.MediaServiceParseProcedure))
	mediakitv1connect.RegisterMediaServiceHandler(srv, svc)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, srv)
	ts := httptest.NewServer(ratelimit.WithClientIP(mux))
	defer ts.Close()

	client := mediakitv1connect.NewMediaServiceClient(
		connect.NewClient(connecthttp.NewTransport(ts.Client(), ts.URL)),
	)

	callParse := func(rawURL, origin, apiKey, powSol string) (*mediakitv1.ParseResponse, *connect.Header, error) {
		ctx, info := connect.NewClientContext(context.Background())
		info.RequestHeader().Set("CF-Connecting-IP", "198.51.100.88")
		if origin != "" {
			info.RequestHeader().Set("Origin", origin)
		}
		if apiKey != "" {
			info.RequestHeader().Set(ratelimit.HeaderAPIKey, apiKey)
		}
		if powSol != "" {
			info.RequestHeader().Set(ratelimit.HeaderPowSolution, powSol)
		}
		resp, err := client.Parse(ctx, &mediakitv1.ParseRequest{RawInput: rawURL})
		return resp, info.ResponseHeader(), err
	}

	// 1. Disallowed origin rejected.
	if _, _, err := callParse("https://example.com/a", "https://evil.example", "", ""); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("expected PermissionDenied for disallowed origin, got %v", err)
	}

	// 2. First 2 distinct MISSes pass with zero PoW.
	if _, _, err := callParse("https://example.com/1", "https://mediakit.example.com", "", ""); err != nil {
		t.Fatalf("1st miss failed: %v", err)
	}
	if _, _, err := callParse("https://example.com/2", "https://mediakit.example.com", "", ""); err != nil {
		t.Fatalf("2nd miss failed: %v", err)
	}

	// 3. Repeated Cache HIT does NOT trigger PoW or burn MISS quota.
	if _, hdr, err := callParse("https://example.com/1", "https://mediakit.example.com", "", ""); err != nil {
		t.Fatalf("cache hit should pass without PoW, got: %v", err)
	} else if hdr.Get("X-Mediakit-Cache") != "HIT" {
		t.Fatalf("expected X-Mediakit-Cache=HIT, got %q", hdr.Get("X-Mediakit-Cache"))
	}

	// 4. 3rd distinct MISS triggers PoW challenge header; solving & retrying succeeds!
	_, hdr3, err3 := callParse("https://example.com/3", "https://mediakit.example.com", "", "")
	if connect.CodeOf(err3) != connect.CodeResourceExhausted {
		t.Fatalf("expected ResourceExhausted with PoW challenge on 3rd miss, got %v", err3)
	}
	challenge := hdr3.Get(ratelimit.HeaderPowChallenge)
	if challenge == "" {
		t.Fatalf("expected %s header on 3rd miss", ratelimit.HeaderPowChallenge)
	}
	sol := solvePowTest(challenge)
	if _, _, err := callParse("https://example.com/3", "https://mediakit.example.com", "", sol); err != nil {
		t.Fatalf("expected solved PoW retry to succeed, got %v", err)
	}

	// 5. Internal API key bypasses Origin, rate limits, and PoW completely.
	if _, _, err := callParse("https://example.com/4", "", "internal-key-1", ""); err != nil {
		t.Fatalf("expected internal API key to bypass guards, got %v", err)
	}
}
