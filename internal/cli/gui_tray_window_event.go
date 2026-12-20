//go:build gui && (windows || (linux && !gtk3))

package cli

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func onTrayWindowMinimise(window *application.WebviewWindow, callback func()) {
	window.OnWindowEvent(events.Common.WindowMinimise, func(*application.WindowEvent) { callback() })
}

func restoreTrayWindow(window *application.WebviewWindow) {
	window.Show()
	window.UnMinimise()
	window.Focus()
}
