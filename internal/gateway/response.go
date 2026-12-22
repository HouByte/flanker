package gateway

import "encoding/json"

func successEnvelope(requestID string, data json.RawMessage) Envelope {
	if len(data) == 0 {
		data = json.RawMessage(`null`)
	}
	return Envelope{RequestID: requestID, Data: append(json.RawMessage(nil), data...)}
}

func failureEnvelope(requestID string, err *Error) Envelope {
	if err == nil {
		err = newError(CodeInternal, "an internal error occurred")
	}
	return Envelope{RequestID: requestID, Error: err}
}
