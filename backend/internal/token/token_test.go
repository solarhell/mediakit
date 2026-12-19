package token

import (
	"testing"
	"time"
)

func TestSealAndOpenRoundTrip(t *testing.T) {
	signer, err := NewSigner("test-shared-secret-0123456789")
	if err != nil {
		t.Fatalf("NewSigner failed: %v", err)
	}

	now := time.Unix(1797500000, 0)
	want := Payload{
		URL:       "https://example.com/video.mp4",
		Headers:   map[string]string{"Referer": "https://www.bilibili.com/"},
		Filename:  "demo.mp4",
		Kind:      KindStream,
		ExpiresAt: now.Add(time.Hour).Unix(),
		TraceID:   "4bf92f3577b34da6a3ce929d0e0e4736",
	}

	tok, err := signer.Seal(want)
	if err != nil {
		t.Fatalf("Seal failed: %v", err)
	}

	got, err := signer.Open(tok, now)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if got.URL != want.URL || got.Filename != want.Filename || got.Kind != want.Kind || got.TraceID != want.TraceID {
		t.Fatalf("payload mismatch: got %+v, want %+v", got, want)
	}
	if got.Headers["Referer"] != want.Headers["Referer"] {
		t.Fatalf("header mismatch: got %v", got.Headers)
	}

	if _, err := signer.Open(tok, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expected expired token error, got nil")
	}
}
