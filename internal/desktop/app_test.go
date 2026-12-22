package desktop

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
)

func TestInfo(t *testing.T) {
	info := (&App{}).Info()
	if info.Name != appName {
		t.Fatalf("Name = %q, want %q", info.Name, appName)
	}
	if info.Version != appVersion {
		t.Fatalf("Version = %q, want %q", info.Version, appVersion)
	}
}

func TestAppInvokeReturnsStructuredEnvelopeFromDesktopWiring(t *testing.T) {
	cfg := config.Config{DataDir: filepath.Join(t.TempDir(), "flanker-data")}
	localCore, err := openDesktopCore(cfg, nil)
	if err != nil {
		t.Fatalf("openDesktopCore() error = %v", err)
	}
	app := newApp(localCore, nil)
	defer func() {
		_ = localCore.Shutdown(context.Background())
	}()

	rawSession := app.Invoke(`{"request_id":"req_session","capability":"session.get","input":{}}`)
	var sessionEnvelope gateway.Envelope
	if err := json.Unmarshal([]byte(rawSession), &sessionEnvelope); err != nil {
		t.Fatalf("decode session envelope: %v", err)
	}
	if sessionEnvelope.Error != nil || sessionEnvelope.RequestID != "req_session" {
		t.Fatalf("session envelope = %+v", sessionEnvelope)
	}
	var session gateway.SessionData
	if err := json.Unmarshal(sessionEnvelope.Data, &session); err != nil {
		t.Fatalf("decode session data: %v", err)
	}
	if session.Workspace.ID == "" || session.User.ID == "" {
		t.Fatalf("session data = %+v", session)
	}

	rawInvalid := app.Invoke(`{`)
	var invalidEnvelope gateway.Envelope
	if err := json.Unmarshal([]byte(rawInvalid), &invalidEnvelope); err != nil {
		t.Fatalf("decode invalid request envelope: %v", err)
	}
	if invalidEnvelope.Error == nil || invalidEnvelope.Error.Code != gateway.CodeInvalidRequest {
		t.Fatalf("invalid envelope = %+v", invalidEnvelope)
	}
	if invalidEnvelope.RequestID == "" {
		t.Fatal("bridge did not generate a request ID for an invalid request")
	}
}

func TestAppInvokeWithoutCoreIsStructured(t *testing.T) {
	raw := newApp(nil, nil).Invoke(`{"request_id":"req_offline","capability":"session.get","input":{}}`)
	var envelope gateway.Envelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("decode offline envelope: %v", err)
	}
	if envelope.Error == nil || envelope.Error.Code != gateway.CodeInternal || envelope.RequestID != "req_offline" {
		t.Fatalf("offline envelope = %+v", envelope)
	}
}

type blockingCore struct {
	entered chan struct{}
	once    sync.Once
}

func (c *blockingCore) Principal() identity.Principal { return identity.Principal{} }

func (c *blockingCore) InvokeJSON(ctx context.Context, _ []byte, fallbackRequestID string) gateway.Envelope {
	c.once.Do(func() { close(c.entered) })
	<-ctx.Done()
	return gateway.Envelope{
		RequestID: fallbackRequestID,
		Error:     &gateway.Error{Code: gateway.CodeCancelled, Message: "request was cancelled"},
	}
}

func (c *blockingCore) Start(context.Context, eventstream.Sink) error { return nil }
func (c *blockingCore) Shutdown(context.Context) error                { return nil }

func TestAppCancelCancelsInFlightRequest(t *testing.T) {
	local := &blockingCore{entered: make(chan struct{})}
	app := newApp(local, nil)
	result := make(chan string, 1)
	go func() {
		result <- app.Invoke(`{"request_id":"req_cancel","capability":"todo.list","workspace_id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","input":{}}`)
	}()
	<-local.entered
	app.Cancel("req_cancel")

	raw := <-result
	var envelope gateway.Envelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("decode cancelled envelope: %v", err)
	}
	if envelope.Error == nil || envelope.Error.Code != gateway.CodeCancelled || envelope.RequestID != "req_cancel" {
		t.Fatalf("cancelled envelope = %+v", envelope)
	}
	app.mu.Lock()
	active := len(app.active)
	app.mu.Unlock()
	if active != 0 {
		t.Fatalf("active request count after completion = %d, want 0", active)
	}
}

func TestWailsEventSinkRequiresRuntimeContext(t *testing.T) {
	if err := (wailsEventSink{}).Publish(context.Background(), []eventstream.Batch{}); err == nil {
		t.Fatal("wailsEventSink published without a Wails runtime context")
	}
}

func TestDesktopWindowAllowsNarrowLayouts(t *testing.T) {
	opts := desktopWindowOptions(&App{}, nil)
	if opts.MinWidth != 390 {
		t.Fatalf("MinWidth = %d, want 390", opts.MinWidth)
	}
	if opts.MinWidth > 720 {
		t.Fatalf("MinWidth = %d, narrow overlays require <= 720", opts.MinWidth)
	}
	if opts.BackgroundColour == nil || opts.BackgroundColour.R != 242 || opts.BackgroundColour.G != 242 || opts.BackgroundColour.B != 247 {
		t.Fatalf("BackgroundColour = %+v, want neutral light 242/242/247", opts.BackgroundColour)
	}
}

func TestWebViewSmokeIsOptInAndReportsChecks(t *testing.T) {
	t.Setenv(webViewSmokeEnv, "")
	if smoke := newWebViewSmokeFromEnv(nil); smoke != nil {
		t.Fatal("webview smoke enabled without explicit opt-in")
	}
	t.Setenv(webViewSmokeEnv, "1")
	smoke := newWebViewSmokeFromEnv(nil)
	if smoke == nil {
		t.Fatal("webview smoke was not enabled")
	}
	smoke.complete(&webViewSmokeReport{
		OK: true,
		Checks: map[string]bool{
			"composition_guard": true,
			"scrolling":         true,
		},
	}, nil)
	report, err := smoke.wait()
	if err != nil {
		t.Fatalf("wait() error = %v", err)
	}
	if !report.OK || len(report.Checks) != 2 || !report.Checks["composition_guard"] {
		t.Fatalf("report = %+v", report)
	}
}

func TestDesktopWindowWiresDomReadySmokeHook(t *testing.T) {
	opts := desktopWindowOptions(&App{}, nil)
	if opts.OnDomReady == nil {
		t.Fatal("OnDomReady hook is not wired")
	}
}
