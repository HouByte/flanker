package desktop

import (
	"context"
	"io/fs"
	"log/slog"
	"os"

	"github.com/HouByte/flanker/internal/buildinfo"
	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/logging"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

const (
	appName    = "FLANKER"
	appVersion = "0.1.0"
)

// AppInfo describes the running desktop application shell.
type AppInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// App is the Wails binding surface for desktop infrastructure.
type App struct {
	ctx    context.Context
	logger *slog.Logger
}

// Info returns static application metadata without exposing host details.
func (a *App) Info() AppInfo {
	return AppInfo{Name: appName, Version: appVersion}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.logger != nil {
		a.logger.Info("desktop shell ready")
	}
}

func (a *App) shutdown(_ context.Context) {
	if a.logger != nil {
		a.logger.Info("desktop shell stopped")
	}
}

// Run starts the Wails desktop shell with the supplied frontend assets.
func Run(assets fs.FS) error {
	app := &App{}

	if !buildinfo.BindingsBuild {
		cfg, err := config.Load()
		if err != nil {
			return fault.Wrap(err, "load configuration")
		}
		if err := cfg.EnsureDataDir(); err != nil {
			return fault.Wrap(err, "prepare application data")
		}

		logger := logging.New(os.Stderr, cfg.LogLevel)
		app.logger = logger
		logger.Info("starting desktop application", "version", appVersion, "data_dir", cfg.DataDir)
	}

	err := wails.Run(&options.App{
		Title:            appName,
		Width:            1120,
		Height:           720,
		MinWidth:         840,
		MinHeight:        560,
		BackgroundColour: &options.RGBA{R: 15, G: 17, B: 19, A: 1},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		return fault.Wrap(err, "run desktop application")
	}
	return nil
}
