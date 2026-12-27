package translation

import "encoding/json"

// encodeRequest encodes one validated translation request for storage.
func encodeRequest(request TranslateRequest) (json.RawMessage, error) {
	encoded, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}
