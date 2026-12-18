package breaker

import (
	"sync"
	"time"
)

// Breaker tracks consecutive failures per key (e.g., node name) and opens
// for cooldown after threshold failures.
type Breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	now       func() time.Time
	states    map[string]*state
}

type state struct {
	failures  int
	openUntil time.Time
}

func New(threshold int, cooldown time.Duration) *Breaker {
	if threshold <= 0 {
		threshold = 3
	}
	if cooldown <= 0 {
		cooldown = 60 * time.Second
	}
	return &Breaker{
		threshold: threshold,
		cooldown:  cooldown,
		now:       time.Now,
		states:    make(map[string]*state),
	}
}

// IsOpen returns true when key is currently tripped and within its cooldown window.
func (b *Breaker) IsOpen(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.states[key]
	if !ok {
		return false
	}
	if st.openUntil.IsZero() {
		return false
	}
	if b.now().After(st.openUntil) {
		st.openUntil = time.Time{}
		st.failures = 0
		return false
	}
	return true
}

// RecordSuccess resets the failure counter for key.
func (b *Breaker) RecordSuccess(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.states, key)
}

// RecordFailure increments consecutive failures and opens the breaker upon reaching threshold.
func (b *Breaker) RecordFailure(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.states[key]
	if !ok {
		st = &state{}
		b.states[key] = st
	}
	st.failures++
	if st.failures >= b.threshold {
		st.openUntil = b.now().Add(b.cooldown)
	}
}
