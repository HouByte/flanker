package desktop

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	desktopCommandEventName = "flanker:desktop-command"
	desktopCommandSettings  = "open-settings"
	desktopCommandOpenTodos = "open-todos"
	desktopCommandOpenTodo  = "open-todo"
)

type desktopCommandPayload struct {
	Command  string `json:"command"`
	Category string `json:"category,omitempty"`
	TodoID   string `json:"todo_id,omitempty"`
}

func desktopApplicationMenu(app *App) *menu.Menu {
	appMenu := menu.NewMenu()
	appMenu.Append(menu.Text("关于 "+appName, nil, func(*menu.CallbackData) {
		app.emitDesktopCommand(desktopCommandSettings, "about")
	}))
	appMenu.Append(menu.Text("设置…", keys.CmdOrCtrl(","), func(*menu.CallbackData) {
		app.emitDesktopCommand(desktopCommandSettings, "")
	}))
	appMenu.Append(menu.Separator())
	appMenu.Append(menu.Text("隐藏 "+appName, keys.CmdOrCtrl("h"), func(*menu.CallbackData) {
		if ctx := app.runtimeContext(); ctx != nil {
			runtime.Hide(ctx)
		}
	}))
	appMenu.Append(menu.Separator())
	appMenu.Append(menu.Text("退出 "+appName, keys.CmdOrCtrl("q"), func(*menu.CallbackData) {
		if ctx := app.runtimeContext(); ctx != nil {
			runtime.Quit(ctx)
		}
	}))

	return menu.NewMenuFromItems(
		menu.SubMenu(appName, appMenu),
		menu.EditMenu(),
		menu.WindowMenu(),
	)
}

func (a *App) emitDesktopCommand(command, category string) {
	if a == nil {
		return
	}
	emitDesktopCommand(a.runtimeContext(), command, category)
}

func emitDesktopCommand(ctx context.Context, command, category string) {
	if ctx == nil {
		return
	}
	showDesktopWindow(ctx)
	emitDesktopPayload(ctx, desktopCommandPayload{
		Command:  command,
		Category: category,
	})
}

func emitDesktopTodoCommand(ctx context.Context, todoID string) {
	if ctx == nil || todoID == "" {
		return
	}
	showDesktopWindow(ctx)
	emitDesktopPayload(ctx, desktopCommandPayload{
		Command: desktopCommandOpenTodo,
		TodoID:  todoID,
	})
}

func emitDesktopPayload(ctx context.Context, payload desktopCommandPayload) {
	if ctx == nil {
		return
	}
	runtime.EventsEmit(ctx, desktopCommandEventName, payload)
}

func showDesktopWindow(ctx context.Context) {
	if ctx == nil {
		return
	}
	runtime.WindowShow(ctx)
	runtime.WindowUnminimise(ctx)
}

func (a *App) runtimeContext() context.Context {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ctx
}
