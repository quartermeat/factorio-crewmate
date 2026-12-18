package main

/*
#cgo pkg-config: x11
#include <X11/Xlib.h>
#include <X11/XKBlib.h>
#include <X11/keysym.h>
#include <stdio.h>
#include <stdlib.h>

// Observe keys and intercept just the two scroll buttons on the verified viewer.
static int watch_input(unsigned long id) {
    Display *d = XOpenDisplay(NULL);
    if (!d) return 1;
    Window root = DefaultRootWindow(d);
    if (!id || id == root) return 1;
    XSelectInput(d, id, KeyPressMask | KeyReleaseMask | FocusChangeMask | StructureNotifyMask);
    for (int button = 4; button <= 5; button++)
        XGrabButton(d, button, AnyModifier, id, False, ButtonPressMask, GrabModeAsync, GrabModeAsync, None, None);
    Bool supported;
    XkbSetDetectableAutoRepeat(d, True, &supported);
    for (;;) {
        XEvent e;
        XNextEvent(d, &e);
        if (e.type == DestroyNotify) return 0;
        if (e.type == FocusOut) puts("reset");
        else {
            Window focus;
            int revert;
            XGetInputFocus(d, &focus, &revert);
            if (focus != id) continue;
            if (e.type == ButtonPress) puts(e.xbutton.button == 4 ? "+" : "-");
            else if (e.type == KeyPress || e.type == KeyRelease) {
                KeySym key = XLookupKeysym(&e.xkey, 0);
                if (key != XK_w && key != XK_a && key != XK_s && key != XK_d) continue;
                if (e.type == KeyPress && (e.xkey.state & (ControlMask | Mod1Mask | Mod4Mask))) continue;
                printf("%c%c\n", e.type == KeyPress ? '>' : '<', (char)key);
            } else continue;
        }
        fflush(stdout);
    }
}
*/
import "C"
import "strconv"

func input(window string) int {
	id, err := strconv.ParseUint(window, 0, 32)
	if err != nil || id == 0 {
		return 1
	}
	return int(C.watch_input(C.ulong(id)))
}
