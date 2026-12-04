//go:build !nogui

package main

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

// The token GTK itself passes to the portals (gtk/gtkopenuriportal.c):
// on Wayland an xdg-activation token for the focused surface and the
// latest input serial, on X11 a startup notification id.
static char *activation_token(void) {
	GdkDisplay *d = gdk_display_get_default();
	if (d == NULL)
		return NULL;
	GdkAppLaunchContext *ctx = gdk_display_get_app_launch_context(d);
	char *tok = g_app_launch_context_get_startup_notify_id(G_APP_LAUNCH_CONTEXT(ctx), NULL, NULL);
	g_object_unref(ctx);
	return tok;
}
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// activationToken asks the compositor, on GTK's thread, for a token that
// lets the app Parkland hands a directory to come to the front: a click
// in Parkland's window is the user input it vouches for. "" when there is
// none (no display, or a compositor without xdg-activation); the file
// manager then opens without being raised (parkland#3).
func activationToken() string {
	var tok string
	application.InvokeSync(func() {
		if c := C.activation_token(); c != nil {
			tok = C.GoString(c)
			C.g_free(C.gpointer(unsafe.Pointer(c)))
		}
	})
	return tok
}
