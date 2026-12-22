package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/bits"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// AntiBot provides zero-third-party SHA-256 Proof-of-Work challenges
// and ephemeral HMAC-hashed IP rate limiting (never logging raw IPs).
type AntiBot struct {
	secret     []byte
	difficulty int // leading zero bits required (16 bits ≈ ~20-40ms in browser)

	mu        sync.Mutex
	usedSalts map[string]time.Time
	buckets   map[string][]time.Time
}

// PoWChallenge is returned by GET /api/challenge for anonymous posting/voting.
type PoWChallenge struct {
	Salt       string `json:"salt"`
	Difficulty int    `json:"difficulty"`
	ExpiresAt  int64  `json:"expires_at"`
	Signature  string `json:"signature"`
}

func NewAntiBot(secret []byte, difficulty int) *AntiBot {
	if difficulty <= 0 {
		difficulty = 16
	}
	return &AntiBot{
		secret:     secret,
		difficulty: difficulty,
		usedSalts:  make(map[string]time.Time),
		buckets:    make(map[string][]time.Time),
	}
}

func (a *AntiBot) IssueChallenge() PoWChallenge {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	salt := hex.EncodeToString(b)
	exp := time.Now().UTC().Add(5 * time.Minute).Unix()
	sig := a.signChallenge(salt, a.difficulty, exp)
	return PoWChallenge{
		Salt:       salt,
		Difficulty: a.difficulty,
		ExpiresAt:  exp,
		Signature:  sig,
	}
}

func (a *AntiBot) VerifySolution(salt, nonce, sig string, expiresAt int64) error {
	if salt == "" || nonce == "" || sig == "" {
		return fmt.Errorf("missing anti-bot challenge solution")
	}
	if time.Now().UTC().Unix() > expiresAt {
		return fmt.Errorf("anti-bot challenge expired")
	}
	expected := a.signChallenge(salt, a.difficulty, expiresAt)
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return fmt.Errorf("invalid challenge signature")
	}

	// Single-use replay protection.
	a.mu.Lock()
	now := time.Now().UTC()
	for k, exp := range a.usedSalts {
		if now.After(exp) {
			delete(a.usedSalts, k)
		}
	}
	if _, exists := a.usedSalts[salt]; exists {
		a.mu.Unlock()
		return fmt.Errorf("challenge already used")
	}
	a.usedSalts[salt] = time.Unix(expiresAt, 0).UTC()
	a.mu.Unlock()

	sum := sha256.Sum256([]byte(salt + ":" + nonce))
	if leadingZeroBits(sum[:]) < a.difficulty {
		return fmt.Errorf("insufficient proof-of-work")
	}
	return nil
}

// Allow enforces an in-memory sliding window rate limit using an HMAC-hashed key.
func (a *AntiBot) Allow(rawKey string, maxReqs int, window time.Duration) bool {
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte("rl:" + rawKey))
	key := hex.EncodeToString(mac.Sum(nil))

	now := time.Now().UTC()
	cutoff := now.Add(-window)

	a.mu.Lock()
	defer a.mu.Unlock()

	prev := a.buckets[key]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxReqs {
		a.buckets[key] = kept
		return false
	}
	a.buckets[key] = append(kept, now)
	return true
}

// AnonActorKey derives a non-reversible ephemeral actor key from the request IP
// so anonymous Tune In/Out signals are deduplicated without storing raw IPs.
func (a *AntiBot) AnonActorKey(r *http.Request) string {
	ip := ClientIP(r)
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte("anon-actor:" + ip))
	return "anon:" + hex.EncodeToString(mac.Sum(nil))[:24]
}

// ClientIP extracts the client IP address safely.
func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if first := strings.TrimSpace(strings.Split(xff, ",")[0]); first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *AntiBot) signChallenge(salt string, diff int, exp int64) string {
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte(fmt.Sprintf("%s:%d:%d", salt, diff, exp)))
	return hex.EncodeToString(mac.Sum(nil))
}

func leadingZeroBits(b []byte) int {
	total := 0
	for _, v := range b {
		if v == 0 {
			total += 8
			continue
		}
		total += bits.LeadingZeros8(v)
		break
	}
	return total
}
