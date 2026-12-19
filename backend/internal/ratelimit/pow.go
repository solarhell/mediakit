package ratelimit

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	HeaderPowChallenge = "X-Mediakit-Pow-Challenge"
	HeaderPowSolution  = "X-Mediakit-Pow"

	minPowDifficulty = 12
	maxPowDifficulty = 22
	powTTL           = 3 * time.Minute
	maxUsedSalts     = 16384
)

// PowVerifier issues and verifies stateless HMAC-signed SHA-256 Proof-of-Work challenges
// bound to client IP, with bounded single-use replay protection.
type PowVerifier struct {
	secret []byte
	nowFn  func() time.Time

	mu        sync.Mutex
	usedSalts map[string]int64
}

func NewPowVerifier(secret string) *PowVerifier {
	if strings.TrimSpace(secret) == "" {
		return nil
	}
	sum := sha256.Sum256([]byte("mediakit:pow:v1:" + secret))
	return &PowVerifier{
		secret:    sum[:],
		nowFn:     time.Now,
		usedSalts: make(map[string]int64, 256),
	}
}

// Issue creates a signed challenge string: "<saltHex>.<expiresUnix>.<difficulty>.<sigHex>".
func (p *PowVerifier) Issue(clientIP string, difficulty int) string {
	if difficulty < minPowDifficulty {
		difficulty = minPowDifficulty
	}
	if difficulty > maxPowDifficulty {
		difficulty = maxPowDifficulty
	}
	var saltBytes [8]byte
	_, _ = rand.Read(saltBytes[:])
	salt := hex.EncodeToString(saltBytes[:])
	expires := p.nowFn().Add(powTTL).Unix()
	sig := p.sign(salt, expires, difficulty, clientIP)
	return fmt.Sprintf("%s.%d.%d.%s", salt, expires, difficulty, sig)
}

// Verify checks a client solution header "<salt>.<expires>.<difficulty>.<sig>.<nonce>"
// against the expected clientIP and minimum difficulty, consuming the salt once verified.
func (p *PowVerifier) Verify(solution, clientIP string, minDifficulty int) error {
	if p == nil {
		return errors.New("pow verifier not configured")
	}
	parts := strings.Split(strings.TrimSpace(solution), ".")
	if len(parts) != 5 {
		return errors.New("malformed pow header")
	}
	salt, expStr, diffStr, sigHex, nonce := parts[0], parts[1], parts[2], parts[3], parts[4]
	if len(salt) != 16 || len(nonce) == 0 || len(nonce) > 32 {
		return errors.New("invalid pow fields")
	}
	expires, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return errors.New("invalid pow expiry")
	}
	nowUnix := p.nowFn().Unix()
	if nowUnix > expires {
		return errors.New("pow challenge expired")
	}
	difficulty, err := strconv.Atoi(diffStr)
	if err != nil || difficulty < minDifficulty || difficulty < minPowDifficulty || difficulty > maxPowDifficulty {
		return errors.New("insufficient pow difficulty")
	}
	expectedSig := p.sign(salt, expires, difficulty, clientIP)
	if !hmac.Equal([]byte(strings.ToLower(sigHex)), []byte(expectedSig)) {
		return errors.New("invalid pow signature")
	}

	digest := sha256.Sum256([]byte(salt + ":" + nonce))
	if !hasLeadingZeroBits(digest[:], difficulty) {
		return errors.New("pow hash does not meet difficulty")
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if _, replayed := p.usedSalts[salt]; replayed {
		return errors.New("pow challenge already redeemed")
	}
	if len(p.usedSalts) >= maxUsedSalts {
		for k, exp := range p.usedSalts {
			if exp < nowUnix {
				delete(p.usedSalts, k)
			}
		}
		if len(p.usedSalts) >= maxUsedSalts {
			clear(p.usedSalts)
		}
	}
	p.usedSalts[salt] = expires
	return nil
}

func (p *PowVerifier) sign(salt string, expires int64, difficulty int, clientIP string) string {
	mac := hmac.New(sha256.New, p.secret)
	_, _ = fmt.Fprintf(mac, "%s.%d.%d.%s", salt, expires, difficulty, clientIP)
	return hex.EncodeToString(mac.Sum(nil)[:8])
}

func hasLeadingZeroBits(digest []byte, bits int) bool {
	fullBytes := bits / 8
	remBits := bits % 8
	if fullBytes > len(digest) || (fullBytes == len(digest) && remBits > 0) {
		return false
	}
	for i := 0; i < fullBytes; i++ {
		if digest[i] != 0 {
			return false
		}
	}
	if remBits > 0 {
		mask := byte(0xFF << (8 - remBits))
		if digest[fullBytes]&mask != 0 {
			return false
		}
	}
	return true
}
