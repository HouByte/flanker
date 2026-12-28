package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// manifest is the subset of the product manifest the update client reads.
type manifest struct {
	Product struct {
		ID string `yaml:"id"`
	} `yaml:"product"`
	Channels []struct {
		ID      string `yaml:"id"`
		Default bool   `yaml:"default"`
	} `yaml:"channels"`
	ReleaseSource struct {
		Type       string `yaml:"type"`
		Repository string `yaml:"repository"`
	} `yaml:"release_source"`
}

// feed is the published update document of one channel.
type feed struct {
	SchemaVersion int           `json:"schema_version"`
	ProductID     string        `json:"product_id"`
	Channel       string        `json:"channel"`
	Releases      []feedRelease `json:"releases"`
}

// feedRelease is one published version of the product.
type feedRelease struct {
	Version    string       `json:"version"`
	ReleasedAt string       `json:"released_at"`
	Targets    []feedTarget `json:"targets"`
}

// feedTarget is one downloadable artifact of a release.
type feedTarget struct {
	TargetID string `json:"target_id"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
}

// loadManifest reads the product manifest shipped with the application.
func loadManifest(path string) (manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest{}, fmt.Errorf("read product manifest: %w", err)
	}
	var parsed manifest
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return manifest{}, fmt.Errorf("decode product manifest: %w", err)
	}
	return parsed, nil
}

// feedURL returns the published feed address of one release channel.
func feedURL(parsed manifest, channel string) (string, error) {
	if parsed.ReleaseSource.Type != "github" {
		return "", fmt.Errorf("release source %q is not supported", parsed.ReleaseSource.Type)
	}
	repository := strings.TrimSpace(parsed.ReleaseSource.Repository)
	if repository == "" {
		return "", fmt.Errorf("release source repository is empty")
	}
	if strings.TrimSpace(channel) == "" {
		return "", fmt.Errorf("release channel is empty")
	}
	return fmt.Sprintf("https://github.com/%s/releases/latest/download/update-%s.json", repository, channel), nil
}

// fetchFeed downloads, verifies and decodes the update feed of one channel.
// The detached signature must come from one of the accepted release keys,
// otherwise the feed is refused.
func fetchFeed(ctx context.Context, client *http.Client, address string, keys []TrustedSigningKey) (feed, error) {
	payload, err := fetchDocument(ctx, client, address)
	if err != nil {
		return feed{}, err
	}
	signatureAddress, err := detachedSignatureAddress(address)
	if err != nil {
		return feed{}, err
	}
	signature, err := fetchDocument(ctx, client, signatureAddress)
	if err != nil {
		return feed{}, fmt.Errorf("fetch update feed signature: %w", err)
	}
	envelope, err := parseFeedSignature(signature)
	if err != nil {
		return feed{}, err
	}
	if err := verifyFeedSignature(payload, envelope, keys); err != nil {
		return feed{}, err
	}
	var parsed feed
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return feed{}, fmt.Errorf("decode feed: %w", err)
	}
	if parsed.SchemaVersion != 1 {
		return feed{}, fmt.Errorf("unsupported feed schema version %d", parsed.SchemaVersion)
	}
	return parsed, nil
}

// detachedSignatureAddress returns the address of the detached feed signature.
func detachedSignatureAddress(address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return "", fmt.Errorf("parse feed address %q: %w", address, err)
	}
	parsed.Path += ".sig"
	return parsed.String(), nil
}

// fetchDocument downloads one document and returns its exact bytes.
func fetchDocument(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("build request for %s: %w", address, err)
	}
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", address, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("request %s failed with status %d", address, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", address, err)
	}
	return body, nil
}

// selectTarget returns the newest release that offers an artifact for the
// running platform together with the flag whether it is newer than the
// running version.
func selectTarget(parsed feed, goos, goarch, currentVersion string) (feedRelease, feedTarget, bool, error) {
	var newest feedRelease
	var newestTarget feedTarget
	found := false
	for _, release := range parsed.Releases {
		for _, target := range release.Targets {
			if !targetMatchesPlatform(target, goos, goarch) {
				continue
			}
			if !found {
				newest = release
				newestTarget = target
				found = true
				continue
			}
			candidate, err := parseVersion(release.Version)
			if err != nil {
				return feedRelease{}, feedTarget{}, false, err
			}
			current, err := parseVersion(newest.Version)
			if err != nil {
				return feedRelease{}, feedTarget{}, false, err
			}
			if candidate.compare(current) > 0 {
				newest = release
				newestTarget = target
			}
		}
	}
	if !found {
		return feedRelease{}, feedTarget{}, false, nil
	}
	newer, err := isNewer(newest.Version, currentVersion)
	if err != nil {
		return feedRelease{}, feedTarget{}, false, err
	}
	return newest, newestTarget, newer, nil
}

// targetMatchesPlatform reports whether a feed artifact serves the platform.
func targetMatchesPlatform(target feedTarget, goos, goarch string) bool {
	if target.OS != goos {
		return false
	}
	return target.Arch == goarch || target.Arch == "universal"
}
