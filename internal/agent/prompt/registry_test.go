package prompt_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"testing/fstest"

	"github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/prompts"
)

func TestRegistryLoadsEmbeddedTranslationBundle(t *testing.T) {
	registry, err := prompt.Load(prompts.FS(), "agents")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	bundle, ok := registry.Bundle("translation", 1)
	if !ok {
		t.Fatal("translation bundle v1 is missing")
	}
	if bundle.SystemPrompt == "" {
		t.Fatal("system prompt must not be empty")
	}
	if bundle.Digest == "" {
		t.Fatal("prompt digest must not be empty")
	}
	if len(bundle.OutputSchema) == 0 {
		t.Fatal("output schema must not be empty")
	}
	if bundle.Model.Slot != "translation" {
		t.Fatalf("model slot = %q, want translation", bundle.Model.Slot)
	}
	if bundle.MaxIterations <= 0 || bundle.Timeout <= 0 {
		t.Fatalf("bundle limits = %d iterations, %s timeout", bundle.MaxIterations, bundle.Timeout)
	}
}

func TestRegistryRejectsDigestMismatch(t *testing.T) {
	fsys := fstest.MapFS{
		"agents/demo/manifest.json": &fstest.MapFile{Data: []byte(`{
			"key": "demo",
			"description": "demo agent",
			"active_version": 1,
			"versions": [
				{
					"version": 1,
					"system_prompt": "v1/system.md",
					"output_schema": "v1/output.schema.json",
					"prompt_sha256": "0000000000000000000000000000000000000000000000000000000000000000",
					"model": {"slot": "quick"},
					"tools": [],
					"max_iterations": 4,
					"timeout_ms": 1000
				}
			]
		}`)},
		"agents/demo/v1/system.md":          &fstest.MapFile{Data: []byte("system prompt")},
		"agents/demo/v1/output.schema.json": &fstest.MapFile{Data: []byte(`{"type":"object"}`)},
	}
	if _, err := prompt.Load(fsys, "agents"); err == nil {
		t.Fatal("Load() must reject a prompt digest mismatch")
	}
}

func TestRegistryRejectsMissingPromptFile(t *testing.T) {
	content := []byte("system prompt")
	sum := sha256.Sum256(content)
	manifest := `{
		"key": "demo",
		"description": "demo agent",
		"active_version": 1,
		"versions": [
			{
				"version": 1,
				"system_prompt": "v1/system.md",
				"output_schema": "v1/output.schema.json",
				"prompt_sha256": "` + hex.EncodeToString(sum[:]) + `",
				"model": {"slot": "quick"},
				"tools": [],
				"max_iterations": 4,
				"timeout_ms": 1000
			}
		]
	}`
	fsys := fstest.MapFS{
		"agents/demo/manifest.json":         &fstest.MapFile{Data: []byte(manifest)},
		"agents/demo/v1/output.schema.json": &fstest.MapFile{Data: []byte(`{"type":"object"}`)},
	}
	if _, err := prompt.Load(fsys, "agents"); err == nil {
		t.Fatal("Load() must reject a missing system prompt file")
	}
}

func TestRegistryRejectsInvalidOutputSchema(t *testing.T) {
	content := []byte("system prompt")
	sum := sha256.Sum256(content)
	manifest := `{
		"key": "demo",
		"description": "demo agent",
		"active_version": 1,
		"versions": [
			{
				"version": 1,
				"system_prompt": "v1/system.md",
				"output_schema": "v1/output.schema.json",
				"prompt_sha256": "` + hex.EncodeToString(sum[:]) + `",
				"model": {"slot": "quick"},
				"tools": [],
				"max_iterations": 4,
				"timeout_ms": 1000
			}
		]
	}`
	fsys := fstest.MapFS{
		"agents/demo/manifest.json":         &fstest.MapFile{Data: []byte(manifest)},
		"agents/demo/v1/system.md":          &fstest.MapFile{Data: content},
		"agents/demo/v1/output.schema.json": &fstest.MapFile{Data: []byte(`["not","an","object"]`)},
	}
	if _, err := prompt.Load(fsys, "agents"); err == nil {
		t.Fatal("Load() must reject an output schema that is not a JSON object")
	}
}

func TestRegistryNormalizesCRLFLineEndings(t *testing.T) {
	lf := []byte("line one\nline two\n")
	sum := sha256.Sum256(lf)
	manifest := `{
		"key": "demo",
		"description": "demo agent",
		"active_version": 1,
		"versions": [
			{
				"version": 1,
				"system_prompt": "v1/system.md",
				"output_schema": "v1/output.schema.json",
				"prompt_sha256": "` + hex.EncodeToString(sum[:]) + `",
				"model": {"slot": "quick"},
				"tools": [],
				"max_iterations": 4,
				"timeout_ms": 1000
			}
		]
	}`
	fsys := fstest.MapFS{
		"agents/demo/manifest.json":         &fstest.MapFile{Data: []byte(manifest)},
		"agents/demo/v1/system.md":          &fstest.MapFile{Data: []byte("line one\r\nline two\r\n")},
		"agents/demo/v1/output.schema.json": &fstest.MapFile{Data: []byte(`{"type":"object"}`)},
	}
	registry, err := prompt.Load(fsys, "agents")
	if err != nil {
		t.Fatalf("Load() must accept a CRLF checkout whose digest matches the LF prompt: %v", err)
	}
	bundle, ok := registry.Bundle("demo", 1)
	if !ok {
		t.Fatal("demo bundle is missing")
	}
	if bundle.SystemPrompt != string(lf) {
		t.Fatalf("system prompt = %q, want LF-normalized content", bundle.SystemPrompt)
	}
}

func TestEmbeddedOutputSchemaIsAJSONObject(t *testing.T) {
	registry, err := prompt.Load(prompts.FS(), "agents")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	bundle, ok := registry.Bundle("translation", 1)
	if !ok {
		t.Fatal("translation bundle v1 is missing")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(bundle.OutputSchema, &object); err != nil || object == nil {
		t.Fatalf("output schema must be a JSON object: %v", err)
	}
}
