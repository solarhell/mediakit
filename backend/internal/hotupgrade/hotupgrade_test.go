package hotupgrade

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "hu-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestColdStartAndTakeoverHandover(t *testing.T) {
	dir := shortTempDir(t)
	sockPath := filepath.Join(dir, "u.sock")

	// 1. Predecessor cold starts on an ephemeral port.
	acq1, err := Acquire(context.Background(), sockPath, []ListenerSpec{{Name: "api", Addr: "127.0.0.1:0"}}, "v1")
	if err != nil {
		t.Fatalf("predecessor Acquire failed: %v", err)
	}
	if acq1.Mode != ModeCold {
		t.Fatalf("expected ModeCold, got %s", acq1.Mode)
	}
	boundAddr := acq1.Listeners["api"].Addr().String()

	srv1 := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("slot-a"))
	})}
	go func() { _ = srv1.Serve(acq1.Listeners["api"]) }()

	upgSrv1, err := acq1.Complete()
	if err != nil {
		t.Fatalf("predecessor Complete failed: %v", err)
	}
	defer func() { _ = upgSrv1.Close() }()

	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	go upgSrv1.Serve(ctx1)

	// 2. Successor takes over the exact bound address via SCM_RIGHTS.
	acq2, err := Acquire(context.Background(), sockPath, []ListenerSpec{{Name: "api", Addr: boundAddr}}, "v2")
	if err != nil {
		t.Fatalf("successor Acquire failed: %v", err)
	}
	if acq2.Mode != ModeTakeover {
		t.Fatalf("expected ModeTakeover, got %s", acq2.Mode)
	}

	srv2 := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("slot-b"))
	})}
	go func() { _ = srv2.Serve(acq2.Listeners["api"]) }()

	upgSrv2, err := acq2.Complete()
	if err != nil {
		t.Fatalf("successor Complete failed: %v", err)
	}
	defer func() { _ = upgSrv2.Close() }()

	// 3. Predecessor must receive Draining() signal after ACK.
	select {
	case <-upgSrv1.Draining():
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for predecessor Draining() after successor ACK")
	}

	_ = srv1.Shutdown(context.Background())
	_ = srv2.Shutdown(context.Background())
}

func TestAbortLeavesPredecessorAlive(t *testing.T) {
	dir := shortTempDir(t)
	sockPath := filepath.Join(dir, "u.sock")

	acq1, err := Acquire(context.Background(), sockPath, []ListenerSpec{{Name: "api", Addr: "127.0.0.1:0"}}, "v1")
	if err != nil {
		t.Fatalf("Acquire failed: %v", err)
	}
	boundAddr := acq1.Listeners["api"].Addr().String()
	upgSrv1, err := acq1.Complete()
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	defer func() { _ = upgSrv1.Close() }()
	defer func() { _ = acq1.Listeners["api"].Close() }()

	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	go upgSrv1.Serve(ctx1)

	acq2, err := Acquire(context.Background(), sockPath, []ListenerSpec{{Name: "api", Addr: boundAddr}}, "v2-broken")
	if err != nil {
		t.Fatalf("successor Acquire failed: %v", err)
	}
	acq2.Abort()

	select {
	case <-upgSrv1.Draining():
		t.Fatal("predecessor should NOT drain when successor aborted before ACK")
	case <-time.After(150 * time.Millisecond):
	}
}
