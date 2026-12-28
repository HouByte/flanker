package updater

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// TrustedSigningKey is one release signing key the application accepts.
type TrustedSigningKey struct {
	ID        string
	PublicKey string
}

// DefaultTrustedSigningKeys returns the release signing keys the application accepts.
// The first entry signs new feeds; older entries stay trusted during a key rotation.
func DefaultTrustedSigningKeys() []TrustedSigningKey {
	return []TrustedSigningKey{
		{ID: "9c4f3d9fd99e91bb", PublicKey: "1/Qy0qh8Al+cBLmzJQYNfCdCZH9nrpbM7oV6bY6fSh4="},
	}
}

// feedSignature is the detached signature of one update feed document.
type feedSignature struct {
	Algorithm string `json:"algorithm"`
	KeyID     string `json:"key_id"`
	Signature string `json:"signature"`
}

// verifyFeedSignature checks the detached signature of an update feed. A feed is
// only trusted when one of the accepted release keys signed its exact bytes.
func verifyFeedSignature(payload []byte, envelope feedSignature, keys []TrustedSigningKey) error {
	if envelope.Algorithm != "ed25519" {
		return fmt.Errorf("update feed signature algorithm %q is not supported", envelope.Algorithm)
	}
	var key *TrustedSigningKey
	for index := range keys {
		if keys[index].ID == envelope.KeyID {
			key = &keys[index]
			break
		}
	}
	if key == nil {
		return fmt.Errorf("update feed signature key %q is not trusted", envelope.KeyID)
	}
	publicKey, err := base64.StdEncoding.DecodeString(key.PublicKey)
	if err != nil {
		return fmt.Errorf("decode trusted update key: %w", err)
	}
	if len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("trusted update key has an unexpected length %d", len(publicKey))
	}
	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil {
		return fmt.Errorf("decode update feed signature: %w", err)
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), payload, signature) {
		return fmt.Errorf("update feed signature does not match the feed document")
	}
	return nil
}

// parseFeedSignature decodes a detached signature document.
func parseFeedSignature(data []byte) (feedSignature, error) {
	var envelope feedSignature
	if err := json.Unmarshal(data, &envelope); err != nil {
		return feedSignature{}, fmt.Errorf("decode update feed signature: %w", err)
	}
	return envelope, nil
}
