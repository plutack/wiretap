//go:build gui && (linux || windows)

package cli

import (
	"context"
	"time"

	guiassets "github.com/plutack/wiretap"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func enableMinimizeToTray(ctx context.Context, app *application.App, window *application.WebviewWindow) {
	// The window and the active tray-hide operation are managed on the UI thread.
	var stopWatching context.CancelFunc
	restore := func() {
		if ctx.Err() != nil {
			return
		}
		if stopWatching != nil {
			stopWatching()
			stopWatching = nil
		}
		window.Show()
		window.UnMinimise()
		window.Focus()
	}
	showWindow := func() { application.InvokeAsync(restore) }

	menu := app.Menu.New()
	menu.Add("Show Wiretap").OnClick(func(*application.Context) { showWindow() })
	menu.AddSeparator()
	menu.Add("Quit Wiretap").OnClick(func(*application.Context) { app.Quit() })

	tray := app.SystemTray.New().SetIcon(guiassets.TrayIcon).SetMenu(menu)
	tray.SetLabel("Wiretap")
	tray.SetTooltip("Wiretap")

	onTrayWindowMinimise(window, func() {
		if !trayAvailable(ctx) {
			return
		}
		application.InvokeAsync(func() {
			if ctx.Err() != nil || stopWatching != nil || !window.IsMinimised() {
				return
			}
			window.Hide()
			watchCtx, cancel := context.WithCancel(ctx)
			stopWatching = cancel
			go watchTrayAvailability(watchCtx, func() {
				application.InvokeAsync(func() {
					if watchCtx.Err() == nil {
						restore()
					}
				})
			})
		})
	})
}

func watchTrayAvailability(ctx context.Context, onUnavailable func()) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !trayAvailable(ctx) {
				onUnavailable()
				return
			}
		}
	}
}
