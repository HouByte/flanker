package portal

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

type stepClock struct{ now time.Time }

func (c *stepClock) Now() time.Time { return c.now }

func TestVisitorKeyBindsCookiePrefixAndUserAgentFamily(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	visitorID, err := NewVisitorID()
	if err != nil {
		t.Fatalf("NewVisitorID() error = %v", err)
	}
	base := DeriveVisitorKey(secret, visitorID, "192.168.1.20", "Mozilla/5.0 Chrome/131.0.0.0 Safari/537.36")
	samePrefix := DeriveVisitorKey(secret, visitorID, "192.168.1.99", "Mozilla/5.0 Chrome/132.0.0.0 Safari/537.36")
	if base != samePrefix {
		t.Fatal("same /24 prefix and Chrome family must derive the same visitor key")
	}
	if base == DeriveVisitorKey(secret, visitorID, "192.168.2.20", "Chrome/131") {
		t.Fatal("different /24 prefix must change the visitor key")
	}
	if base == DeriveVisitorKey(secret, visitorID, "192.168.1.20", "Firefox/131") {
		t.Fatal("different user-agent family must change the visitor key")
	}
	otherID, _ := NewVisitorID()
	if base == DeriveVisitorKey(secret, otherID, "192.168.1.20", "Chrome/131") {
		t.Fatal("different cookie ID must change the visitor key")
	}
	if IPPrefix("2001:db8:abcd:12::1") != "2001:db8:abcd:12::/64" {
		t.Fatalf("IPv6 /64 prefix = %q", IPPrefix("2001:db8:abcd:12::1"))
	}
	if !IsLoopback("127.0.0.1") || !IsLoopback("::1") || IsLoopback("192.168.1.2") {
		t.Fatal("loopback classification is incorrect")
	}
}

func TestRateLimiterAllowsFivePerMinuteAndFiftyPerHour(t *testing.T) {
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	clock := &stepClock{now: base}
	limiter := NewRateLimiter(clock)
	key := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for i := 0; i < 5; i++ {
		if err := limiter.Allow(key); err != nil {
			t.Fatalf("attempt %d rejected: %v", i+1, err)
		}
	}
	err := limiter.Allow(key)
	var limitErr *platform.RateLimitError
	if !errors.As(err, &limitErr) || limitErr.RetryAfterSeconds < 1 {
		t.Fatalf("sixth attempt error = %v, want RateLimitError", err)
	}
	clock.now = clock.now.Add(time.Minute)
	if err := limiter.Allow(key); err != nil {
		t.Fatalf("attempt after one minute rejected: %v", err)
	}

	hourClock := &stepClock{now: base.Add(24 * time.Hour)}
	hourLimiter := NewRateLimiter(hourClock)
	for i := 0; i < 50; i++ {
		hourClock.now = hourClock.now.Add(time.Minute)
		if err := hourLimiter.Allow(key); err != nil {
			t.Fatalf("hourly attempt %d rejected early: %v", i+1, err)
		}
	}
	if err := hourLimiter.Allow(key); err == nil {
		t.Fatal("51st hourly attempt unexpectedly allowed")
	}
}

func TestLoadOrCreateVisitorSecretPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "portal-visitor.key")
	first, err := LoadOrCreateVisitorSecret(path)
	if err != nil {
		t.Fatalf("first LoadOrCreateVisitorSecret() error = %v", err)
	}
	second, err := LoadOrCreateVisitorSecret(path)
	if err != nil {
		t.Fatalf("second LoadOrCreateVisitorSecret() error = %v", err)
	}
	if len(first) != 32 || string(first) != string(second) {
		t.Fatalf("visitor secret did not persist: %d bytes / %d bytes", len(first), len(second))
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat visitor secret: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("visitor secret mode = %o, want 600", info.Mode().Perm())
		}
	}
}
