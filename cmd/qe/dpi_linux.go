package main

/*
#cgo pkg-config: x11
#include <X11/Xlib.h>
#include <stdlib.h>

// Xft.dpi includes both GNOME's integer scale and the user's text scaling.
// The physical display dimensions alone do not describe that preference.
static double desktopDPI(void) {
 Display *d = XOpenDisplay(NULL);
 if (!d) return 0;
 const char *value = XGetDefault(d, "Xft", "dpi");
 double dpi = value ? atof(value) : 0;
 XCloseDisplay(d);
 return dpi;
}
*/
import "C"

func xftDPI() float64 { return float64(C.desktopDPI()) }
