package einoruntime

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/HouByte/flanker/internal/model"
)

type testStatusError struct {
	StatusCode int
}

func (e *testStatusError) Error() string {
	return fmt.Sprintf("upstream status code: %d", e.StatusCode)
}

func TestClassifyError(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		code      string
		retryable bool
		status    model.VerifyStatus
	}{
		{name: "unauthorized", err: &testStatusError{StatusCode: 401}, code: ErrorCodeUnauthorized, status: model.VerifyStatusUnauthorized},
		{name: "rate limited", err: &testStatusError{StatusCode: 429}, code: ErrorCodeRateLimited, retryable: true, status: model.VerifyStatusFailed},
		{name: "server error", err: &testStatusError{StatusCode: 503}, code: ErrorCodeUpstreamError, retryable: true, status: model.VerifyStatusFailed},
		{name: "model missing", err: errors.New("model not found"), code: ErrorCodeModelNotFound, status: model.VerifyStatusFailed},
		{name: "timeout", err: context.DeadlineExceeded, code: ErrorCodeTimeout, retryable: true, status: model.VerifyStatusUnreachable},
		{name: "connection refused", err: errors.New("dial tcp 127.0.0.1:1: connection refused"), code: ErrorCodeUnreachable, retryable: true, status: model.VerifyStatusUnreachable},
		{name: "tool unsupported", err: errors.New("tool calling is unsupported"), code: ErrorCodeToolCallingUnsupported, status: model.VerifyStatusUnsupported},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info := ClassifyError(test.err)
			if info.Code != test.code || info.Retryable != test.retryable {
				t.Fatalf("ClassifyError() = %+v, want code=%s retryable=%v", info, test.code, test.retryable)
			}
			if got := info.VerifyStatus(); got != test.status {
				t.Fatalf("VerifyStatus() = %q, want %q", got, test.status)
			}
		})
	}
}

func TestClassifiedErrorPreservesStableSemantics(t *testing.T) {
	classified := ClassifiedError(&testStatusError{StatusCode: 429}, "provider throttled")
	if classified.Code != ErrorCodeRateLimited || !classified.Retryable || classified.StatusCode != 429 {
		t.Fatalf("ClassifiedError() = %+v", classified)
	}
	info := ClassifyError(classified)
	if info.Code != ErrorCodeRateLimited || !info.Retryable {
		t.Fatalf("ClassifyError(classified) = %+v", info)
	}
}
