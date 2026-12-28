package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// downloadArtifact stores a feed artifact in the stable directory. The digest is
// verified before the temporary file replaces the final artifact name.
func downloadArtifact(
	ctx context.Context,
	client *http.Client,
	target feedTarget,
	directory string,
	progress func(downloaded, total int64),
	verify func(digest string) error,
) (string, error) {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", fmt.Errorf("create update directory: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		return "", fmt.Errorf("build download request: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("download artifact: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed with status %d", response.StatusCode)
	}
	temporary, err := os.CreateTemp(directory, ".download-*")
	if err != nil {
		return "", fmt.Errorf("create download file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(temporary, hash), response.Body)
	if err != nil {
		_ = temporary.Close()
		return "", fmt.Errorf("write artifact: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close artifact: %w", err)
	}
	if target.Size > 0 && written != target.Size {
		return "", fmt.Errorf("artifact size mismatch: expected %d, got %d", target.Size, written)
	}
	if progress != nil {
		progress(written, target.Size)
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if verify != nil {
		if err := verify(digest); err != nil {
			return "", err
		}
	}
	destination := filepath.Join(directory, artifactName(target.URL))
	if err := os.Rename(temporaryPath, destination); err != nil {
		return "", fmt.Errorf("store artifact: %w", err)
	}
	if err := os.Chmod(destination, 0o600); err != nil && runtime.GOOS != "windows" {
		return "", fmt.Errorf("restrict artifact permissions: %w", err)
	}
	return destination, nil
}

// artifactName returns the file name of a download address.
func artifactName(address string) string {
	trimmed := strings.TrimSuffix(address, "/")
	index := strings.LastIndexByte(trimmed, '/')
	if index < 0 {
		return "artifact"
	}
	name := trimmed[index+1:]
	if name == "" {
		return "artifact"
	}
	return name
}
