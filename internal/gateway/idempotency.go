package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

func hashOpaque(prefix, value string) string {
	sum := sha256.Sum256([]byte(prefix + value))
	return hex.EncodeToString(sum[:])
}

func principalHash(actor identity.Actor) string {
	return hashOpaque("flanker:principal:v1:", string(actor.Type)+":"+actor.ID)
}

func idempotencyKeyHash(rawKey string) string {
	return hashOpaque("flanker:idempotency:v1:", rawKey)
}

func requestHash(capabilityName string, workspaceID platform.ID, input json.RawMessage) string {
	canonical := canonicalJSON(input)
	var builder strings.Builder
	builder.WriteString("flanker:request:v1:")
	builder.WriteString(workspaceID.String())
	builder.WriteByte(':')
	builder.WriteString(capabilityName)
	builder.WriteByte(':')
	builder.Write(canonical)
	sum := sha256.Sum256([]byte(builder.String()))
	return hex.EncodeToString(sum[:])
}

func canonicalJSON(raw json.RawMessage) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return trimmed
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return trimmed
	}
	return encoded
}
