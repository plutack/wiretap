//go:build gui && linux && gtk3

package cli

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdint.h>

extern void wiretap_tray_window_minimized(uintptr_t handle);
extern void wiretap_tray_window_destroyed(uintptr_t handle);

static gboolean wiretap_tray_state_changed(GtkWidget *widget, GdkEventWindowState *event, gpointer data) {
	if ((event->changed_mask & event->new_window_state & GDK_WINDOW_STATE_ICONIFIED) != 0) {
		wiretap_tray_window_minimized((uintptr_t)data);
	}
	return FALSE;
}

static void wiretap_tray_free_callback(gpointer data, GClosure *closure) {
	wiretap_tray_window_destroyed((uintptr_t)data);
}

static void wiretap_tray_connect(void *window, uintptr_t handle) {
	g_signal_connect_data(window, "window-state-event", G_CALLBACK(wiretap_tray_state_changed),
	                      (gpointer)handle, wiretap_tray_free_callback, 0);
}
*/
import "C"

import (
	"runtime/cgo"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func restoreTrayWindow(window *application.WebviewWindow) {
	if native := window.NativeWindow(); native != nil {
		// Clear GTK's iconified state before mapping the withdrawn window.
		// Otherwise the window manager can iconify it again as it reappears.
		C.gtk_window_deiconify((*C.GtkWindow)(native))
	}
	window.Show()
	window.Focus()
}

func onTrayWindowMinimise(window *application.WebviewWindow, callback func()) {
	// Wails beta.8 emits WindowMinimise on GTK4 and Windows. Its GTK3
	// backend does not forward GDK window-state events.
	var connected sync.Once
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			if native := window.NativeWindow(); native != nil {
				connected.Do(func() {
					C.wiretap_tray_connect(native, C.uintptr_t(cgo.NewHandle(callback)))
				})
			}
		})
	})
}

//export wiretap_tray_window_minimized
func wiretap_tray_window_minimized(handle C.uintptr_t) {
	go cgo.Handle(handle).Value().(func())()
}

//export wiretap_tray_window_destroyed
func wiretap_tray_window_destroyed(handle C.uintptr_t) {
	cgo.Handle(handle).Delete()
}
