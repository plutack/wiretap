//go:build gui && !linux && !windows

package cli

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func enableMinimizeToTray(context.Context, *application.App, *application.WebviewWindow) {}
