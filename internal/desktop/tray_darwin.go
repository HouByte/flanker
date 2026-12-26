//go:build darwin

package desktop

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>

void flanker_status_item_install(void);
void flanker_status_item_remove(void);
void flanker_popover_update(const char *json);
void flanker_popover_quick_add_result(int ok, const char *message);
*/
import "C"

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"unsafe"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type darwinTray struct {
	app  *App
	name string

	mu      sync.Mutex
	ctx     context.Context
	started bool
}

var (
	activeDarwinTrayMu sync.RWMutex
	activeDarwinTray   *darwinTray
)

func newDesktopTray(app *App, name string, _ *slog.Logger) desktopTray {
	return &darwinTray{app: app, name: name}
}

func (t *darwinTray) Start(ctx context.Context) {
	t.mu.Lock()
	if t.started {
		t.mu.Unlock()
		return
	}
	t.ctx = ctx
	t.started = true
	t.mu.Unlock()

	activeDarwinTrayMu.Lock()
	activeDarwinTray = t
	activeDarwinTrayMu.Unlock()
	C.flanker_status_item_install()
}

func (t *darwinTray) Stop() {
	t.mu.Lock()
	if !t.started {
		t.mu.Unlock()
		return
	}
	t.started = false
	t.ctx = nil
	t.mu.Unlock()

	activeDarwinTrayMu.Lock()
	if activeDarwinTray == t {
		activeDarwinTray = nil
	}
	activeDarwinTrayMu.Unlock()
	C.flanker_status_item_remove()
}

func (t *darwinTray) context() context.Context {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ctx
}

func dispatchDarwinTrayAction(action func(*darwinTray, context.Context)) {
	activeDarwinTrayMu.RLock()
	tray := activeDarwinTray
	activeDarwinTrayMu.RUnlock()
	if tray == nil {
		return
	}
	ctx := tray.context()
	if ctx == nil {
		return
	}
	go action(tray, ctx)
}

//export flankerStatusItemOpen
func flankerStatusItemOpen() {
	dispatchDarwinTrayAction(func(_ *darwinTray, ctx context.Context) {
		showDesktopWindow(ctx)
	})
}

//export flankerStatusItemSettings
func flankerStatusItemSettings() {
	dispatchDarwinTrayAction(func(_ *darwinTray, ctx context.Context) {
		emitDesktopCommand(ctx, desktopCommandSettings, "")
	})
}

//export flankerStatusItemAbout
func flankerStatusItemAbout() {
	dispatchDarwinTrayAction(func(_ *darwinTray, ctx context.Context) {
		emitDesktopCommand(ctx, desktopCommandSettings, "about")
	})
}

//export flankerStatusItemQuit
func flankerStatusItemQuit() {
	dispatchDarwinTrayAction(func(_ *darwinTray, ctx context.Context) {
		wailsRuntime.Quit(ctx)
	})
}

//export flankerPopoverRefresh
func flankerPopoverRefresh() {
	dispatchDarwinTrayAction(func(tray *darwinTray, _ context.Context) {
		if tray.app == nil {
			sendPopoverSnapshot(popoverSnapshot{Error: "本地核心不可用"})
			return
		}
		sendPopoverSnapshot(tray.app.loadPopoverSnapshot())
	})
}

//export flankerPopoverQuickAdd
func flankerPopoverQuickAdd(title *C.char) {
	value := strings.TrimSpace(C.GoString(title))
	if value == "" {
		sendQuickAddResult(false, "请输入待办标题")
		return
	}
	dispatchDarwinTrayAction(func(tray *darwinTray, _ context.Context) {
		if tray.app == nil {
			sendQuickAddResult(false, "本地核心不可用")
			return
		}
		if err := tray.app.quickAddPopoverTodo(value); err != nil {
			sendQuickAddResult(false, err.Error())
			return
		}
		sendQuickAddResult(true, "")
		sendPopoverSnapshot(tray.app.loadPopoverSnapshot())
	})
}

//export flankerPopoverOpenWindow
func flankerPopoverOpenWindow() {
	dispatchDarwinTrayAction(func(_ *darwinTray, ctx context.Context) {
		showDesktopWindow(ctx)
	})
}

//export flankerPopoverOpenTodos
func flankerPopoverOpenTodos() {
	dispatchDarwinTrayAction(func(_ *darwinTray, ctx context.Context) {
		showDesktopWindow(ctx)
		emitDesktopPayload(ctx, desktopCommandPayload{Command: desktopCommandOpenTodos})
	})
}

//export flankerPopoverOpenSettings
func flankerPopoverOpenSettings() {
	dispatchDarwinTrayAction(func(_ *darwinTray, ctx context.Context) {
		emitDesktopCommand(ctx, desktopCommandSettings, "")
	})
}

//export flankerPopoverOpenTodo
func flankerPopoverOpenTodo(todoID *C.char) {
	value := strings.TrimSpace(C.GoString(todoID))
	if value == "" {
		return
	}
	dispatchDarwinTrayAction(func(_ *darwinTray, ctx context.Context) {
		emitDesktopTodoCommand(ctx, value)
	})
}

func sendPopoverSnapshot(snapshot popoverSnapshot) {
	if snapshot.Items == nil {
		snapshot.Items = []popoverTodo{}
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return
	}
	value := C.CString(string(encoded))
	defer C.free(unsafe.Pointer(value))
	C.flanker_popover_update(value)
}

func sendQuickAddResult(ok bool, message string) {
	result := C.int(0)
	if ok {
		result = 1
	}
	value := C.CString(message)
	defer C.free(unsafe.Pointer(value))
	C.flanker_popover_quick_add_result(result, value)
}
