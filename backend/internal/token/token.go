package token

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

const (
	Version     = 1
	AAD         = "mediakit-proxy-v1"
	DefaultTTL  = 45 * time.Minute
	KindStream  = "stream"
	KindImage   = "img"
	KindHLS     = "hls"
	nonceLength = 12
)

// Payload is the wire format shared with the Rust Cloudflare Worker stream-proxy.
type Payload struct {
	Version   int               `json:"version"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Filename  string            `json:"filename,omitempty"`
	Kind      string            `json:"kind"`
	ExpiresAt int64             `json:"expires_at"`
	TraceID   string            `json:"trace_id,omitempty"`
}

// Signer encrypts and decrypts stateless capability tokens using AES-256-GCM.
type Signer struct {
	aead cipher.AEAD
}

// NewSigner derives a 32-byte AES-256 key via SHA-256(secret), matching the Rust Worker.
func NewSigner(secret string) (*Signer, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("proxy secret must not be empty")
	}
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Signer{aead: aead}, nil
}

// Seal encrypts payload into a URL-safe base64 token (no padding): base64url(nonce || ciphertext || tag).
func (s *Signer) Seal(p Payload) (string, error) {
	if p.Version == 0 {
		p.Version = Version
	}
	if p.ExpiresAt == 0 {
		p.ExpiresAt = time.Now().Add(DefaultTTL).Unix()
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("marshal payload: %w", err)
	}

	nonce := make([]byte, nonceLength)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}

	sealed := s.aead.Seal(nonce, nonce, raw, []byte(AAD))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Open decrypts and validates a token against the current time.
func (s *Signer) Open(tokenStr string, now time.Time) (*Payload, error) {
	raw, err := base64.RawURLEncoding.DecodeString(tokenStr)
	if err != nil {
		return nil, fmt.Errorf("decode base64url: %w", err)
	}
	if len(raw) <= nonceLength+s.aead.Overhead() {
		return nil, errors.New("token too short")
	}

	nonce := raw[:nonceLength]
	ciphertext := raw[nonceLength:]
	plain, err := s.aead.Open(nil, nonce, ciphertext, []byte(AAD))
	if err != nil {
		return nil, fmt.Errorf("decrypt token: %w", err)
	}

	var p Payload
	if err := json.Unmarshal(plain, &p); err != nil {
		return nil, fmt.Errorf("unmarshal payload: %w", err)
	}
	if p.Version != Version {
		return nil, fmt.Errorf("unsupported token version: %d", p.Version)
	}
	if p.ExpiresAt <= now.Unix() {
		return nil, errors.New("token expired")
	}
	return &p, nil
}

// BuildProxyURL seals a payload and formats the full Worker URL.
func (s *Signer) BuildProxyURL(baseURL string, p Payload) (string, error) {
	tok, err := s.Seal(p)
	if err != nil {
		return "", err
	}
	base := strings.TrimRight(baseURL, "/")
	path := "/stream"
	switch p.Kind {
	case KindImage:
		path = "/img"
	case KindHLS:
		path = "/hls"
	}
	return fmt.Sprintf("%s%s?token=%s", base, path, url.QueryEscape(tok)), nil
}
