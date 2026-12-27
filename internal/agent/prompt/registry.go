// Package prompt loads the immutable built-in agent prompt assets.
//
// The registry validates every manifest at load time: referenced files must
// exist, the recorded digest must match the prompt file, and the output
// contract must be a valid JSON object. A mismatch fails the whole load so a
// binary never runs with a wrong prompt.
package prompt

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"
)

// DefaultMaxIterations bounds the agent tool loop when a manifest omits it.
const DefaultMaxIterations = 8

// DefaultTimeout bounds one agent execution when a manifest omits it.
const DefaultTimeout = 2 * time.Minute

// ModelPolicy is the model selection policy declared by one prompt version.
type ModelPolicy struct {
	Slot      string `json:"slot"`
	BindingID string `json:"binding_id,omitempty"`
}

// ManifestVersion describes one immutable prompt version.
type ManifestVersion struct {
	Version       int         `json:"version"`
	SystemPrompt  string      `json:"system_prompt"`
	OutputSchema  string      `json:"output_schema"`
	PromptSHA256  string      `json:"prompt_sha256"`
	Model         ModelPolicy `json:"model"`
	Tools         []string    `json:"tools"`
	MaxIterations int         `json:"max_iterations"`
	TimeoutMs     int64       `json:"timeout_ms"`
}

// Manifest is the on-disk description of one built-in agent.
type Manifest struct {
	Key           string            `json:"key"`
	Description   string            `json:"description"`
	ActiveVersion int               `json:"active_version"`
	Versions      []ManifestVersion `json:"versions"`
}

// Bundle is one resolved prompt version with its content loaded.
type Bundle struct {
	AgentKey      string
	Description   string
	Version       int
	SystemPrompt  string
	OutputSchema  json.RawMessage
	Digest        string
	Model         ModelPolicy
	Tools         []string
	MaxIterations int
	Timeout       time.Duration
}

// Registry is an immutable lookup of built-in agent prompt bundles.
type Registry struct {
	bundles map[string]map[int]Bundle
	active  map[string]int
	keys    []string
}

// Load reads every agent manifest under root and validates the referenced assets.
func Load(fsys fs.FS, root string) (*Registry, error) {
	if fsys == nil {
		return nil, errors.New("prompt filesystem is required")
	}
	root = strings.Trim(strings.TrimSpace(root), "/")
	if root == "" {
		root = "."
	}
	entries, err := fs.ReadDir(fsys, root)
	if err != nil {
		return nil, fmt.Errorf("read prompt root: %w", err)
	}
	registry := &Registry{bundles: map[string]map[int]Bundle{}, active: map[string]int{}}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		key := entry.Name()
		bundles, activeVersion, err := loadAgent(fsys, root, key)
		if err != nil {
			return nil, err
		}
		registry.bundles[key] = bundles
		registry.active[key] = activeVersion
		registry.keys = append(registry.keys, key)
	}
	sort.Strings(registry.keys)
	return registry, nil
}

func loadAgent(fsys fs.FS, root, key string) (map[int]Bundle, int, error) {
	dir := path.Join(root, key)
	raw, err := fs.ReadFile(fsys, path.Join(dir, "manifest.json"))
	if err != nil {
		return nil, 0, fmt.Errorf("read prompt manifest for %s: %w", key, err)
	}
	var manifest Manifest
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return nil, 0, fmt.Errorf("parse prompt manifest for %s: %w", key, err)
	}
	if manifest.Key != key {
		return nil, 0, fmt.Errorf("prompt manifest %s declares key %s", key, manifest.Key)
	}
	if strings.TrimSpace(manifest.Description) == "" {
		return nil, 0, fmt.Errorf("prompt manifest %s requires a description", key)
	}
	if len(manifest.Versions) == 0 {
		return nil, 0, fmt.Errorf("prompt manifest %s requires at least one version", key)
	}

	bundles := make(map[int]Bundle, len(manifest.Versions))
	for _, version := range manifest.Versions {
		bundle, err := loadVersion(fsys, dir, key, manifest.Description, version)
		if err != nil {
			return nil, 0, err
		}
		if _, exists := bundles[bundle.Version]; exists {
			return nil, 0, fmt.Errorf("prompt manifest %s declares version %d twice", key, bundle.Version)
		}
		bundles[bundle.Version] = bundle
	}
	if _, ok := bundles[manifest.ActiveVersion]; !ok {
		return nil, 0, fmt.Errorf("prompt manifest %s has no active version %d", key, manifest.ActiveVersion)
	}
	return bundles, manifest.ActiveVersion, nil
}

func loadVersion(fsys fs.FS, dir, key, description string, version ManifestVersion) (Bundle, error) {
	if version.Version <= 0 {
		return Bundle{}, fmt.Errorf("prompt manifest %s has an invalid version", key)
	}
	if strings.TrimSpace(version.SystemPrompt) == "" {
		return Bundle{}, fmt.Errorf("prompt manifest %s version %d requires a system prompt", key, version.Version)
	}
	promptPath := path.Join(dir, version.SystemPrompt)
	content, err := fs.ReadFile(fsys, promptPath)
	if err != nil {
		return Bundle{}, fmt.Errorf("read system prompt %s: %w", promptPath, err)
	}
	// Line endings follow the checkout platform; the digest always covers the
	// LF-normalized prompt so Windows and Unix produce the same bundle.
	content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	if !strings.EqualFold(digest, version.PromptSHA256) {
		return Bundle{}, fmt.Errorf("system prompt %s digest mismatch", promptPath)
	}

	bundle := Bundle{
		AgentKey:      key,
		Description:   description,
		Version:       version.Version,
		SystemPrompt:  string(content),
		Digest:        digest,
		Model:         version.Model,
		Tools:         append([]string(nil), version.Tools...),
		MaxIterations: version.MaxIterations,
		Timeout:       time.Duration(version.TimeoutMs) * time.Millisecond,
	}
	if bundle.MaxIterations <= 0 {
		bundle.MaxIterations = DefaultMaxIterations
	}
	if bundle.Timeout <= 0 {
		bundle.Timeout = DefaultTimeout
	}
	if strings.TrimSpace(version.OutputSchema) != "" {
		schemaPath := path.Join(dir, version.OutputSchema)
		raw, err := fs.ReadFile(fsys, schemaPath)
		if err != nil {
			return Bundle{}, fmt.Errorf("read output schema %s: %w", schemaPath, err)
		}
		if !json.Valid(raw) {
			return Bundle{}, fmt.Errorf("output schema %s is not valid JSON", schemaPath)
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil || object == nil {
			return Bundle{}, fmt.Errorf("output schema %s must be a JSON object", schemaPath)
		}
		bundle.OutputSchema = json.RawMessage(raw)
	}
	return bundle, nil
}

// Bundle returns one prompt bundle by agent key and version.
func (r *Registry) Bundle(key string, version int) (Bundle, bool) {
	if r == nil {
		return Bundle{}, false
	}
	versions, ok := r.bundles[key]
	if !ok {
		return Bundle{}, false
	}
	bundle, ok := versions[version]
	return bundle, ok
}

// ActiveBundle returns the bundle of the active version of one agent.
func (r *Registry) ActiveBundle(key string) (Bundle, bool) {
	if r == nil {
		return Bundle{}, false
	}
	version, ok := r.active[key]
	if !ok {
		return Bundle{}, false
	}
	return r.Bundle(key, version)
}

// Keys returns every registered agent key in lexical order.
func (r *Registry) Keys() []string {
	if r == nil {
		return nil
	}
	return append([]string(nil), r.keys...)
}
