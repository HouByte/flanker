//go:build windows

package desktop

import (
	"context"
	_ "embed"
	"log/slog"
	goruntime "runtime"
	"sync"
	"time"

	"github.com/energye/systray"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed assets/tray.ico
var trayIcon []byte

type windowsTray struct {
	name string

	mu      sync.Mutex
	ctx     context.Context
	ready   chan struct{}
	done    chan struct{}
	started bool
	stopped bool
}

func newDesktopTray(_ *App, name string, _ *slog.Logger) desktopTray {
	return &windowsTray{name: name}
}

func (t *windowsTray) Start(ctx context.Context) {
	t.mu.Lock()
	if t.started || t.stopped {
		t.mu.Unlock()
		return
	}
	t.ctx = ctx
	t.ready = make(chan struct{})
	t.done = make(chan struct{})
	t.started = true
	ready, done := t.ready, t.done
	t.mu.Unlock()

	go func() {
		defer close(done)
		// The tray window and its message pump must stay on one OS thread.
		goruntime.LockOSThread()
		defer goruntime.UnlockOSThread()
		systray.Run(func() {
			t.onReady(ready)
		}, func() {})
	}()
}

func (t *windowsTray) Stop() {
	t.mu.Lock()
	if !t.started || t.stopped {
		t.mu.Unlock()
		return
	}
	t.stopped = true
	ready, done := t.ready, t.done
	t.mu.Unlock()

	select {
	case <-ready:
	case <-done:
		return
	case <-time.After(2 * time.Second):
		return
	}

	systray.Quit()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func (t *windowsTray) onReady(ready chan struct{}) {
	systray.SetIcon(trayIcon)
	systray.SetTooltip(t.name)
	show := func() {
		t.showWindow()
	}
	systray.SetOnClick(func(systray.IMenu) {
		show()
	})
	systray.SetOnDClick(func(systray.IMenu) {
		show()
	})

	openItem := systray.AddMenuItem("打开 "+t.name, "显示主窗口")
	openItem.Click(show)
	systray.AddSeparator()
	quitItem := systray.AddMenuItem("退出 "+t.name, "退出应用")
	quitItem.Click(func() {
		t.quitApplication()
	})
	close(ready)
}

func (t *windowsTray) showWindow() {
	if ctx := t.context(); ctx != nil {
		showDesktopWindow(ctx)
	}
}

func (t *windowsTray) quitApplication() {
	if ctx := t.context(); ctx != nil {
		wailsRuntime.Quit(ctx)
	}
}

func (t *windowsTray) context() context.Context {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ctx
}
