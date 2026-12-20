//go:build gui && windows

package cli

import (
	"context"
	"syscall"
	"unsafe"
)

var (
	findWindow      = syscall.NewLazyDLL("user32.dll").NewProc("FindWindowW")
	taskbarClass, _ = syscall.UTF16PtrFromString("Shell_TrayWnd")
)

func trayAvailable(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	taskbar, _, _ := findWindow.Call(uintptr(unsafe.Pointer(taskbarClass)), 0)
	return taskbar != 0
}
