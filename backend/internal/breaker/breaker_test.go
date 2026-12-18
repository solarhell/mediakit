package breaker

import (
	"testing"
	"time"
)

func TestBreakerTripsAndRecovers(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	b := New(3, 60*time.Second)
	b.now = func() time.Time { return now }

	if b.IsOpen("node-a") {
		t.Fatal("breaker should start closed")
	}
	b.RecordFailure("node-a")
	b.RecordFailure("node-a")
	if b.IsOpen("node-a") {
		t.Fatal("breaker should not open before threshold")
	}
	b.RecordFailure("node-a")
	if !b.IsOpen("node-a") {
		t.Fatal("breaker should open at threshold")
	}

	// Still open before cooldown elapses.
	now = now.Add(30 * time.Second)
	if !b.IsOpen("node-a") {
		t.Fatal("breaker should stay open during cooldown")
	}

	// Recovers after cooldown.
	now = now.Add(31 * time.Second)
	if b.IsOpen("node-a") {
		t.Fatal("breaker should close after cooldown")
	}

	b.RecordFailure("node-a")
	b.RecordSuccess("node-a")
	b.RecordFailure("node-a")
	if b.IsOpen("node-a") {
		t.Fatal("success should reset failure count")
	}
}
