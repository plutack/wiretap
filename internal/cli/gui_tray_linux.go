//go:build gui && linux

package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"
)

func trayAvailable(parent context.Context) bool {
	if parent.Err() != nil {
		return false
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}

	ctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
	defer cancel()
	const watcher = "org.kde.StatusNotifierWatcher"
	// Check the host and Wails' actual item registration. A watcher can run
	// without a panel that displays icons.
	var properties map[string]dbus.Variant
	err = conn.Object(watcher, "/StatusNotifierWatcher").
		CallWithContext(ctx, "org.freedesktop.DBus.Properties.GetAll", dbus.FlagNoAutoStart, watcher).
		Store(&properties)
	if err != nil {
		return false
	}
	host, _ := properties["IsStatusNotifierHostRegistered"].Value().(bool)
	items, _ := properties["RegisteredStatusNotifierItems"].Value().([]string)
	names := conn.Names()
	return host && (slices.Contains(items, fmt.Sprintf("org.kde.StatusNotifierItem-%d-1/StatusNotifierItem", os.Getpid())) ||
		(len(names) > 0 && slices.Contains(items, names[0]+"/StatusNotifierItem")))
}
