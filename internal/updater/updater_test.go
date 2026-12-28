package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseVersionOrdersReleases(t *testing.T) {
	cases := []struct {
		left  string
		right string
		want  int
	}{
		{"0.0.4", "0.0.3", 1},
		{"0.0.3", "0.0.4", -1},
		{"0.1.0", "0.0.9", 1},
		{"1.0.0", "0.9.9", 1},
		{"0.0.4", "0.0.4", 0},
		{"0.0.5-beta.1", "0.0.5", -1},
		{"0.0.5-beta.2", "0.0.5-beta.1", 1},
	}
	for _, item := range cases {
		left, err := parseVersion(item.left)
		if err != nil {
			t.Fatalf("parseVersion(%q) error = %v", item.left, err)
		}
		right, err := parseVersion(item.right)
		if err != nil {
			t.Fatalf("parseVersion(%q) error = %v", item.right, err)
		}
		if got := left.compare(right); got != item.want {
			t.Fatalf("compare(%q, %q) = %d, want %d", item.left, item.right, got, item.want)
		}
	}
}

func TestIsNewerRejectsUnparsableVersion(t *testing.T) {
	if _, err := isNewer("0.0", "0.0.4"); err == nil {
		t.Fatal("isNewer accepted a malformed version")
	}
}

func TestSelectTargetPicksNewestPlatformRelease(t *testing.T) {
	published := feed{
		SchemaVersion: 1,
		Releases: []feedRelease{
			{Version: "0.0.5", Targets: []feedTarget{{OS: "windows", Arch: "amd64", URL: "https://example.test/5.msi"}}},
			{Version: "0.0.6", Targets: []feedTarget{{OS: "darwin", Arch: "universal", URL: "https://example.test/6.dmg"}}},
			{Version: "0.0.7", Targets: []feedTarget{{OS: "windows", Arch: "amd64", URL: "https://example.test/7.msi"}}},
		},
	}
	release, target, newer, err := selectTarget(published, "windows", "amd64", "0.0.5")
	if err != nil {
		t.Fatal(err)
	}
	if !newer {
		t.Fatal("expected a newer release")
	}
	if release.Version != "0.0.7" || target.URL != "https://example.test/7.msi" {
		t.Fatalf("release = %+v, target = %+v", release, target)
	}
}

func TestSelectTargetReportsCurrentRelease(t *testing.T) {
	published := feed{
		SchemaVersion: 1,
		Releases: []feedRelease{
			{Version: "0.0.4", Targets: []feedTarget{{OS: "windows", Arch: "amd64", URL: "https://example.test/4.msi"}}},
		},
	}
	release, _, newer, err := selectTarget(published, "windows", "amd64", "0.0.4")
	if err != nil {
		t.Fatal(err)
	}
	if newer {
		t.Fatal("expected the running version to be current")
	}
	if release.Version != "0.0.4" {
		t.Fatalf("release version = %q", release.Version)
	}
}

func TestFeedURLUsesManifestRepository(t *testing.T) {
	path := filepath.Join(t.TempDir(), "product.yaml")
	content := "product:\n  id: flanker\nrelease_source:\n  type: github\n  repository: HouByte/flanker\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	parsed, err := loadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	address, err := feedURL(parsed, "stable")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://github.com/HouByte/flanker/releases/latest/download/update-stable.json"
	if address != want {
		t.Fatalf("feed url = %q, want %q", address, want)
	}
}

func TestDownloadArtifactVerifiesDigest(t *testing.T) {
	payload := []byte("flanker-artifact")
	sum := sha256.Sum256(payload)
	expected := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write(payload)
	}))
	defer server.Close()

	directory := t.TempDir()
	path, err := downloadArtifact(context.Background(), server.Client(), feedTarget{
		URL:    server.URL + "/flanker-0.0.5.msi",
		SHA256: expected,
		Size:   int64(len(payload)),
	}, directory, nil, func(computed string) error {
		if computed != expected {
			return os.ErrInvalid
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "flanker-0.0.5.msi" {
		t.Fatalf("artifact name = %q", filepath.Base(path))
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != string(payload) {
		t.Fatalf("artifact content = %q", stored)
	}
}

func TestDownloadArtifactRejectsDigestMismatch(t *testing.T) {
	payload := []byte("flanker-artifact")
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write(payload)
	}))
	defer server.Close()

	_, err := downloadArtifact(context.Background(), server.Client(), feedTarget{
		URL:    server.URL + "/flanker-0.0.5.msi",
		SHA256: strings.Repeat("0", 64),
		Size:   int64(len(payload)),
	}, t.TempDir(), nil, func(digest string) error {
		if digest == strings.Repeat("0", 64) {
			return nil
		}
		return os.ErrInvalid
	})
	if err == nil {
		t.Fatal("downloadArtifact accepted a mismatching digest")
	}
}

func TestPrepareDownloadsAndVerifiesRelease(t *testing.T) {
	payload := []byte("flanker-artifact")
	sum := sha256.Sum256(payload)
	artifact := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write(payload)
	}))
	defer artifact.Close()

	published := feed{
		SchemaVersion: 1,
		ProductID:     "flanker",
		Channel:       "stable",
		Releases: []feedRelease{
			{Version: "9.9.9", Targets: []feedTarget{{
				TargetID: "test",
				OS:       runtime.GOOS,
				Arch:     "universal",
				URL:      artifact.URL + "/flanker-9.9.9.dmg",
				SHA256:   hex.EncodeToString(sum[:]),
				Size:     int64(len(payload)),
			}}},
		},
	}
	encoded, err := json.Marshal(published)
	if err != nil {
		t.Fatal(err)
	}
	server, keys := newSignedFeedServer(t, encoded)
	defer server.Close()

	manager := newTestManager(t, server.URL, keys)
	if err := manager.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := manager.Snapshot()
	if snapshot.State != "ready" || snapshot.Version != "9.9.9" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	stored := filepath.Join(manager.stableDir, "flanker-9.9.9.dmg")
	if _, err := os.Stat(stored); err != nil {
		t.Fatalf("prepared artifact is missing: %v", err)
	}
}

func TestPrepareReportsCurrentVersion(t *testing.T) {
	published := feed{
		SchemaVersion: 1,
		Releases: []feedRelease{{
			Version: "0.0.4",
			Targets: []feedTarget{{OS: runtime.GOOS, Arch: "universal", URL: "https://example.test/0.0.4.dmg"}},
		}},
	}
	encoded, err := json.Marshal(published)
	if err != nil {
		t.Fatal(err)
	}
	server, keys := newSignedFeedServer(t, encoded)
	defer server.Close()

	manager := newTestManager(t, server.URL, keys)
	if err := manager.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := manager.Snapshot()
	if snapshot.State != "current" || snapshot.Version != "0.0.4" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

func TestPrepareRefusesUnsignedFeed(t *testing.T) {
	published := feed{SchemaVersion: 1, Releases: []feedRelease{{Version: "0.0.4"}}}
	encoded, err := json.Marshal(published)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, ".sig") {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = writer.Write(encoded)
	}))
	defer server.Close()

	manager := newTestManager(t, server.URL, nil)
	err = manager.Prepare(context.Background())
	if err == nil {
		t.Fatal("Prepare accepted an unsigned feed")
	}
	if snapshot := manager.Snapshot(); snapshot.State != "error" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

func TestPrepareRefusesTamperedFeed(t *testing.T) {
	published := feed{SchemaVersion: 1, Releases: []feedRelease{{Version: "0.0.4"}}}
	encoded, err := json.Marshal(published)
	if err != nil {
		t.Fatal(err)
	}
	server, keys := newSignedFeedServer(t, encoded)
	defer server.Close()

	tampered := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, ".sig") {
			_, _ = writer.Write([]byte(signatureDocument(keys, encoded)))
			return
		}
		_, _ = writer.Write([]byte(`{"schema_version":1,"product_id":"flanker","channel":"stable","generated_at":"2026-01-01T00:00:00Z","releases":[]}`))
	}))
	defer tampered.Close()

	manager := newTestManager(t, tampered.URL, keys)
	if err := manager.Prepare(context.Background()); err == nil {
		t.Fatal("Prepare accepted a tampered feed")
	}
}

func TestConsumeResultReportsInstalledVersion(t *testing.T) {
	manager := newTestManager(t, "https://example.test/update.json", nil)
	manager.currentVersion = "0.0.5"
	pending := pendingUpdate{SchemaVersion: 1, Version: "0.0.5", PreviousVersion: "0.0.4"}
	data, err := json.Marshal(pending)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manager.stableDir, pendingFileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := manager.ConsumeResult()
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "updated" || result.Version != "0.0.5" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(manager.stableDir, pendingFileName)); !os.IsNotExist(err) {
		t.Fatal("pending update file was not removed")
	}
}

func TestConsumeResultReportsMissingInstallation(t *testing.T) {
	manager := newTestManager(t, "https://example.test/update.json", nil)
	manager.currentVersion = "0.0.4"
	pending := pendingUpdate{SchemaVersion: 1, Version: "0.0.5", PreviousVersion: "0.0.4"}
	data, err := json.Marshal(pending)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manager.stableDir, pendingFileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := manager.ConsumeResult()
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "failed" || result.Error == nil || result.Error.Code != "update_not_applied" {
		t.Fatalf("result = %+v", result)
	}
}

func newSignedFeedServer(t *testing.T, payload []byte) (*httptest.Server, []TrustedSigningKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keys := []TrustedSigningKey{{
		ID:        "test-key",
		PublicKey: base64.StdEncoding.EncodeToString(publicKey),
	}}
	signature := ed25519.Sign(privateKey, payload)
	document := fmt.Sprintf(
		"{\"algorithm\":\"ed25519\",\"key_id\":%q,\"signature\":%q}\n",
		keys[0].ID,
		base64.StdEncoding.EncodeToString(signature),
	)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, ".sig") {
			_, _ = writer.Write([]byte(document))
			return
		}
		_, _ = writer.Write(payload)
	}))
	return server, keys
}

func signatureDocument(keys []TrustedSigningKey, payload []byte) string {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return ""
	}
	_ = publicKey
	signature := ed25519.Sign(privateKey, payload)
	return fmt.Sprintf(
		"{\"algorithm\":\"ed25519\",\"key_id\":%q,\"signature\":%q}\n",
		keys[0].ID,
		base64.StdEncoding.EncodeToString(signature),
	)
}

func newTestManager(t *testing.T, address string, keys []TrustedSigningKey) *Manager {
	t.Helper()
	root := t.TempDir()
	manager, err := New(Options{
		ManifestPath:       filepath.Join(root, "product.yaml"),
		StableDir:          filepath.Join(root, "updater"),
		RelaunchPath:       filepath.Join(root, "Flanker.app"),
		CurrentVersion:     "0.0.4",
		Channel:            DefaultChannel,
		FeedURL:            address,
		TrustedSigningKeys: keys,
	})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}
