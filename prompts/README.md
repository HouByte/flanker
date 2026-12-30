# Built-in prompt assets

This directory holds the immutable prompt assets of the built-in agents.

    prompts/
      embed.go                      go:embed entry point, exposes a read-only filesystem
      agents/<agent_key>/
        manifest.json               agent description and version index
        v<n>/system.md              system prompt of one version
        v<n>/output.schema.json     structured output contract of one version

Rules:

- System prompts and output schemas live only here. Go source must never contain prompt text.
- A prompt change always creates a new version directory. Published versions stay in the tree so
  historical runs keep their exact prompt and digest.
- `manifest.json` records the SHA-256 digest of each `system.md`. The registry refuses to start when
  a file is missing, the digest does not match, or the output schema is not a valid JSON object.
- Assets are embedded into the binary and cannot be modified at runtime.
- A built-in prompt may be a template rendered by its domain runtime, for example the Portal prompt. The template stays immutable here; each run records the rendered prompt and digest in its execution snapshot.
