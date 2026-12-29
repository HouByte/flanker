package portal

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

const visitorSecretBytes = 32

// LoadOrCreateVisitorSecret loads the stable HMAC key used for visitor ownership.
func LoadOrCreateVisitorSecret(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("visitor secret path is required")
	}
	loaded, err := os.ReadFile(path)
	if err == nil {
		if len(loaded) != visitorSecretBytes {
			return nil, fmt.Errorf("visitor secret must contain %d bytes", visitorSecretBytes)
		}
		return loaded, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read visitor secret: %w", err)
	}

	secret := make([]byte, visitorSecretBytes)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate visitor secret: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return LoadOrCreateVisitorSecret(path)
	}
	if err != nil {
		return nil, fmt.Errorf("create visitor secret: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(path)
		}
	}()
	if _, err := file.Write(secret); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("write visitor secret: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("sync visitor secret: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close visitor secret: %w", err)
	}
	cleanup = false
	return secret, nil
}

// NewVisitorID returns one opaque browser credential value.
func NewVisitorID() (string, error) {
	value := make([]byte, visitorSecretBytes)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generate visitor ID: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

// ValidateVisitorID reports whether raw is one canonical visitor cookie value.
func ValidateVisitorID(raw string) bool {
	if raw == "" || len(raw) > 128 {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	return err == nil && len(decoded) == visitorSecretBytes
}

// DeriveVisitorKey binds one browser cookie to an IP prefix and user-agent family.
func DeriveVisitorKey(secret []byte, visitorID, ip, userAgent string) string {
	mac := hmac.New(sha256.New, secret)
	writeHMACPart(mac, "visitor-v1")
	writeHMACPart(mac, visitorID)
	writeHMACPart(mac, IPPrefix(ip))
	writeHMACPart(mac, UserAgentFamily(userAgent))
	return hex.EncodeToString(mac.Sum(nil))
}

type stringWriter interface {
	Write([]byte) (int, error)
}

func writeHMACPart(writer stringWriter, value string) {
	_, _ = writer.Write([]byte(value))
	_, _ = writer.Write([]byte{0})
}

// ClientIP extracts an IP address from a net/http RemoteAddr value.
func ClientIP(remoteAddr string) string {
	trimmed := strings.TrimSpace(remoteAddr)
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	}
	trimmed = strings.Trim(trimmed, "[]")
	if ip := net.ParseIP(trimmed); ip != nil {
		return ip.String()
	}
	return ""
}

// IPPrefix returns the IPv4 /24 or IPv6 /64 network prefix used for ownership.
func IPPrefix(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(strings.Trim(raw, "[]")))
	if ip == nil {
		return "unknown"
	}
	if ipv4 := ip.To4(); ipv4 != nil {
		return ipv4.Mask(net.CIDRMask(24, 32)).String() + "/24"
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// IsLoopback reports whether raw identifies the local machine.
func IsLoopback(raw string) bool {
	ip := net.ParseIP(strings.TrimSpace(strings.Trim(raw, "[]")))
	return ip != nil && ip.IsLoopback()
}

// UserAgentFamily reduces a user agent to the coarse family used by visitor keys.
func UserAgentFamily(raw string) string {
	value := strings.ToLower(raw)
	switch {
	case strings.Contains(value, "edg/") || strings.Contains(value, "edge/"):
		return "edge"
	case strings.Contains(value, "firefox/") || strings.Contains(value, "fxios/"):
		return "firefox"
	case strings.Contains(value, "chrome/") || strings.Contains(value, "crios/"):
		return "chrome"
	case strings.Contains(value, "safari/") || strings.Contains(value, "version/"):
		return "safari"
	case strings.Contains(value, "curl/"):
		return "curl"
	case strings.Contains(value, "python-requests"):
		return "python"
	default:
		return "other"
	}
}

// RateLimiter enforces per-visitor message budgets of 5/minute and 50/hour.
type RateLimiter struct {
	mu      sync.Mutex
	clock   platform.Clock
	windows map[string][]time.Time
}

// NewRateLimiter creates a visitor message limiter backed by the supplied clock.
func NewRateLimiter(clock platform.Clock) *RateLimiter {
	if clock == nil {
		clock = platform.SystemClock{}
	}
	return &RateLimiter{clock: clock, windows: make(map[string][]time.Time)}
}

// Allow records one message attempt or returns a retryable rate-limit error.
func (l *RateLimiter) Allow(visitorKey string) error {
	if l == nil {
		return errors.New("rate limiter is nil")
	}
	now := platform.NormalizeTime(l.clock.Now())
	l.mu.Lock()
	defer l.mu.Unlock()

	attempts := l.windows[visitorKey]
	cutoff := now.Add(-time.Hour)
	kept := attempts[:0]
	for _, attempt := range attempts {
		if attempt.After(cutoff) {
			kept = append(kept, attempt)
		}
	}
	attempts = kept
	if len(attempts) == 0 {
		delete(l.windows, visitorKey)
	}

	minuteCount := 0
	var oldestMinute time.Time
	minuteCutoff := now.Add(-time.Minute)
	for _, attempt := range attempts {
		if attempt.After(minuteCutoff) {
			minuteCount++
			if oldestMinute.IsZero() || attempt.Before(oldestMinute) {
				oldestMinute = attempt
			}
		}
	}
	if minuteCount >= 5 {
		l.windows[visitorKey] = attempts
		return platform.NewRateLimit(retrySeconds(now, oldestMinute.Add(time.Minute)), "每分钟最多提问 5 次")
	}
	if len(attempts) >= 50 {
		l.windows[visitorKey] = attempts
		return platform.NewRateLimit(retrySeconds(now, attempts[0].Add(time.Hour)), "每小时最多提问 50 次")
	}
	attempts = append(attempts, now)
	l.windows[visitorKey] = attempts
	return nil
}

func retrySeconds(now, retryAt time.Time) int {
	wait := retryAt.Sub(now)
	if wait <= 0 {
		return 1
	}
	seconds := int((wait + time.Second - 1) / time.Second)
	if seconds < 1 {
		return 1
	}
	return seconds
}
