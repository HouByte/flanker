package secret

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/HouByte/flanker/internal/platform"
)

const testWorkspace = platform.ID("01J0000000000000000000000A")

func TestMemoryStoreRoundTrip(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	ref, err := store.Put(ctx, testWorkspace, "secret-value")
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if !strings.HasPrefix(ref, "secret:"+testWorkspace.String()+":") {
		t.Fatalf("reference = %q, want a workspace-scoped opaque reference", ref)
	}
	if strings.Contains(ref, "secret-value") {
		t.Fatal("reference must not contain the credential value")
	}
	value, err := store.Get(ctx, ref)
	if err != nil || value != "secret-value" {
		t.Fatalf("Get() = %q, %v", value, err)
	}
	ok, err := store.Has(ctx, ref)
	if err != nil || !ok {
		t.Fatalf("Has() = %v, %v, want true", ok, err)
	}
	if err := store.Delete(ctx, ref); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if ok, err := store.Has(ctx, ref); err != nil || ok {
		t.Fatalf("Has(after delete) = %v, %v, want false", ok, err)
	}
	if _, err := store.Get(ctx, ref); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("Get(after delete) error = %v, want not found", err)
	}
}

type fakeKeyring struct {
	items  map[string]string
	fail   error
	getErr error
}

func (f *fakeKeyring) Set(service, user, password string) error {
	if f.fail != nil {
		return f.fail
	}
	if f.items == nil {
		f.items = map[string]string{}
	}
	f.items[service+"|"+user] = password
	return nil
}

func (f *fakeKeyring) Get(service, user string) (string, error) {
	if f.getErr != nil {
		return "", f.getErr
	}
	value, ok := f.items[service+"|"+user]
	if !ok {
		return "", errFakeNotFound
	}
	return value, nil
}

func (f *fakeKeyring) Delete(service, user string) error {
	delete(f.items, service+"|"+user)
	return nil
}

var errFakeNotFound = errors.New("fake keyring: not found")

func TestKeyringStoreRoundTripAndUnavailableFailure(t *testing.T) {
	backend := &fakeKeyring{}
	store := newKeyringStore("FlankerTest", backend)
	ctx := context.Background()
	ref, err := store.Put(ctx, testWorkspace, "keyring-value")
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	value, err := store.Get(ctx, ref)
	if err != nil || value != "keyring-value" {
		t.Fatalf("Get() = %q, %v", value, err)
	}
	if err := store.Delete(ctx, ref); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	unavailable := newKeyringStore("FlankerTest", &fakeKeyring{fail: errors.New("locked")})
	if _, err := unavailable.Put(ctx, testWorkspace, "value"); err == nil {
		t.Fatal("Put() error = nil, want explicit keyring unavailability")
	} else {
		var validation *platform.ValidationError
		if !errors.As(err, &validation) || validation.Code != "unavailable" {
			t.Fatalf("Put() error = %v, want an unavailable validation error", err)
		}
	}
}
