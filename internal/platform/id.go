package platform

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

// ID is a canonical uppercase 26-character ULID.
type ID string

// Generator creates globally unique IDs.
type Generator interface {
	NewID() (ID, error)
}

// Clock supplies current time for domain operations.
type Clock interface {
	Now() time.Time
}

// SystemClock returns UTC wall-clock time.
type SystemClock struct{}

// Now returns the current UTC time.
func (SystemClock) Now() time.Time {
	return time.Now().UTC()
}

// ULIDGenerator creates monotonic ULIDs using a configured clock and entropy source.
type ULIDGenerator struct {
	mu      sync.Mutex
	clock   func() time.Time
	entropy io.Reader
}

// NewULIDGenerator creates a generator backed by system time and crypto/rand.
func NewULIDGenerator() *ULIDGenerator {
	return NewULIDGeneratorWith(time.Now, rand.Reader)
}

// NewULIDGeneratorWith creates a generator with an explicit clock and entropy source.
func NewULIDGeneratorWith(clock func() time.Time, entropy io.Reader) *ULIDGenerator {
	if clock == nil {
		clock = time.Now
	}
	if entropy == nil {
		entropy = rand.Reader
	}
	return &ULIDGenerator{
		clock:   clock,
		entropy: ulid.Monotonic(entropy, 0),
	}
}

// NewID returns a new monotonic ULID.
func (g *ULIDGenerator) NewID() (ID, error) {
	if g == nil {
		return "", errors.New("nil ULID generator")
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.clock()
	if now.IsZero() {
		return "", errors.New("cannot generate ID from zero time")
	}
	ms := uint64(now.UTC().UnixMilli())
	if ms > ulid.MaxTime() {
		return "", fmt.Errorf("time %s exceeds ULID range", now.UTC().Format(time.RFC3339Nano))
	}

	id, err := ulid.New(ms, g.entropy)
	if err != nil {
		return "", fmt.Errorf("generate ULID: %w", err)
	}
	return ID(id.String()), nil
}

// ParseID validates and canonicalizes a ULID string.
func ParseID(raw string) (ID, error) {
	if len(raw) != ulid.EncodedSize {
		return "", fmt.Errorf("invalid ULID length %d", len(raw))
	}
	id, err := ulid.ParseStrict(raw)
	if err != nil {
		return "", fmt.Errorf("invalid ULID: %w", err)
	}
	canonical := ID(id.String())
	if string(canonical) != raw {
		return "", errors.New("ULID is not canonical uppercase")
	}
	return canonical, nil
}

// String returns the canonical ULID text.
func (id ID) String() string {
	return string(id)
}

// Valid reports whether id is a canonical ULID.
func (id ID) Valid() bool {
	_, err := ParseID(string(id))
	return err == nil
}

// Revision is a monotonic aggregate revision used for optimistic concurrency.
type Revision int64

// InitialRevision is the revision assigned to newly created mutable records.
const InitialRevision Revision = 1

// Next returns the next revision.
func (r Revision) Next() Revision {
	return r + 1
}

// Valid reports whether r is a positive revision.
func (r Revision) Valid() bool {
	return r >= InitialRevision
}

// NormalizeTime truncates t to UTC millisecond precision.
func NormalizeTime(t time.Time) time.Time {
	return t.UTC().Truncate(time.Millisecond)
}

// UnixMillis converts t to UTC Unix milliseconds.
func UnixMillis(t time.Time) int64 {
	return t.UTC().UnixMilli()
}

// TimeFromMillis converts UTC Unix milliseconds to time.Time in UTC.
func TimeFromMillis(ms int64) time.Time {
	return time.UnixMilli(ms).UTC()
}
