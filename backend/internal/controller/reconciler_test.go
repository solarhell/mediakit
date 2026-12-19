package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	mediakitv1 "github.com/solarhell/mediakit/backend/gen/mediakit/v1"
	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
)

type stubNodeClient struct {
	mediakitv1connect.NodeServiceClient
	healthFn func() (*mediakitv1.HealthResponse, error)
}

func (s stubNodeClient) Health(
	_ context.Context,
	_ *mediakitv1.HealthRequest,
) (*mediakitv1.HealthResponse, error) {
	return s.healthFn()
}

func TestReconcilerProbesHealthyAndUnhealthyNodes(t *testing.T) {
	r := NewReconciler([]Target{
		{
			Name:   "cn-home",
			Region: "cn-residential",
			URL:    "https://cn-home.example.com",
			Client: stubNodeClient{healthFn: func() (*mediakitv1.HealthResponse, error) {
				return &mediakitv1.HealthResponse{
					NodeId:            "cn-home",
					Region:            "cn-residential",
					DlpAvailable:      true,
					KitesurfAvailable: true,
				}, nil
			}},
		},
		{
			Name:   "hk-backup",
			Region: "overseas",
			URL:    "https://hk.example.com",
			Client: stubNodeClient{healthFn: func() (*mediakitv1.HealthResponse, error) {
				return nil, errors.New("connection refused")
			}},
		},
	}, time.Minute, nil)

	r.ProbeAll(context.Background())

	if !r.IsHealthy("cn-home") {
		t.Fatal("expected cn-home to be healthy")
	}
	if r.IsHealthy("hk-backup") {
		t.Fatal("expected hk-backup to be unhealthy")
	}

	snap := r.Snapshot()
	if len(snap) != 2 || !snap[0].DlpAvailable || snap[1].LastError == "" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
}
