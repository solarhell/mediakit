package store

import (
	"context"
	"testing"
	"time"
)

func TestSQLiteStorePermanentMetadataAndSummary(t *testing.T) {
	s, err := Open(":memory:", nil)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	now := time.Now().UTC()
	rec := &MediaRecord{
		NormalizedURL:   "https://www.bilibili.com/video/BV1GJ411x7h7",
		Platform:        "bilibili",
		Title:           "Never Gonna Give You Up",
		Author:          "Rick",
		DurationSeconds: 212,
		Kind:            "MEDIA_KIND_VIDEO",
	}

	// Same URL parsed twice (1 miss, 1 cache hit) + 1 failed parse.
	s.RecordParse(rec, ParseEvent{Platform: "bilibili", NormalizedURL: rec.NormalizedURL, ResolvedBy: "native:cn-lab", Success: true, LatencyMs: 420, CreatedAt: now})
	s.RecordParse(rec, ParseEvent{Platform: "bilibili", NormalizedURL: rec.NormalizedURL, ResolvedBy: "native:cn-lab", CacheHit: true, Success: true, LatencyMs: 2, CreatedAt: now})
	s.RecordParse(nil, ParseEvent{Platform: "douyin", NormalizedURL: "https://v.douyin.com/dead/", Success: false, ErrorCode: "not_found", LatencyMs: 300, CreatedAt: now})

	// Wait briefly for async writer to commit.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		sum, err := s.Summary(context.Background())
		if err == nil && sum.TotalParses == 2 {
			if sum.TodayParses != 2 || sum.UniqueItems != 1 || sum.ByPlatform["bilibili"] != 2 {
				t.Fatalf("unexpected summary: %+v", sum)
			}
			if err := s.Close(); err != nil {
				t.Fatalf("Close failed: %v", err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for async sqlite writes")
}
