package platform

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestULIDGeneratorIsCanonicalAndMonotonic(t *testing.T) {
	fixed := time.Date(2026, 12, 22, 8, 30, 45, 123456789, time.FixedZone("CST", 8*3600))
	g := NewULIDGeneratorWith(
		func() time.Time { return fixed },
		bytes.NewReader(bytes.Repeat([]byte{0x42}, 64)),
	)

	first, err := g.NewID()
	if err != nil {
		t.Fatalf("NewID() error = %v", err)
	}
	second, err := g.NewID()
	if err != nil {
		t.Fatalf("NewID() error = %v", err)
	}

	if !first.Valid() || !second.Valid() {
		t.Fatalf("generated IDs are not valid ULIDs: %q %q", first, second)
	}
	if len(first) != 26 || strings.ToLower(string(first)) == string(first) {
		t.Fatalf("first ID = %q, want canonical uppercase ULID", first)
	}
	if second <= first {
		t.Fatalf("IDs are not monotonic: first=%q second=%q", first, second)
	}

	parsed, err := ParseID(string(first))
	if err != nil {
		t.Fatalf("ParseID() error = %v", err)
	}
	if parsed != first {
		t.Fatalf("ParseID() = %q, want %q", parsed, first)
	}
}

func TestParseIDRejectsInvalidValues(t *testing.T) {
	for _, raw := range []string{"", "short", strings.Repeat("!", 26), strings.Repeat("Z", 26)} {
		if _, err := ParseID(raw); err == nil {
			t.Fatalf("ParseID(%q) unexpectedly succeeded", raw)
		}
	}

	valid := "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if _, err := ParseID(valid); err != nil {
		t.Fatalf("ParseID(%q) error = %v", valid, err)
	}
	if _, err := ParseID(strings.ToLower(valid)); err == nil {
		t.Fatal("ParseID accepted lowercase non-canonical ULID")
	}
}

func TestUnixMillisecondConversions(t *testing.T) {
	input := time.Date(2026, 12, 22, 8, 30, 45, 987654321, time.FixedZone("CST", 8*3600))
	ms := UnixMillis(input)
	if ms != 1797899445987 {
		t.Fatalf("UnixMillis() = %d, want 1797899445987", ms)
	}
	got := TimeFromMillis(ms)
	if got.Location() != time.UTC {
		t.Fatalf("TimeFromMillis() location = %v, want UTC", got.Location())
	}
	if got.UnixMilli() != ms {
		t.Fatalf("round-trip milliseconds = %d, want %d", got.UnixMilli(), ms)
	}
	normalized := NormalizeTime(input)
	if normalized.Nanosecond()%int(time.Millisecond) != 0 {
		t.Fatalf("NormalizeTime() retained sub-millisecond precision: %v", normalized)
	}
}

func TestSystemClockIsUTC(t *testing.T) {
	now := (SystemClock{}).Now()
	if now.Location() != time.UTC {
		t.Fatalf("SystemClock location = %v, want UTC", now.Location())
	}
}

func TestULIDGeneratorRejectsZeroClock(t *testing.T) {
	g := NewULIDGeneratorWith(func() time.Time { return time.Time{} }, bytes.NewReader(make([]byte, 32)))
	_, err := g.NewID()
	if err == nil {
		t.Fatal("NewID() unexpectedly succeeded for zero clock")
	}
}

func TestParseIDErrorWrapped(t *testing.T) {
	_, err := ParseID("bad")
	if err == nil || errors.Is(err, ErrValidation) {
		t.Fatalf("ParseID() error = %v, want plain parse failure", err)
	}
}
