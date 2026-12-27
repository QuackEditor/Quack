#if defined(__linux__) || defined(__FreeBSD__) || defined(__NetBSD__) || defined(__OpenBSD__)
#define QUACK_X11
#include <X11/Xlib.h>
#include <poll.h>

// SDL interns EWMH atoms even when there is no window manager.
static bool hasWindowManager(Display *d, Window root) {
    XWindowAttributes attrs;
    return XGetWindowAttributes(d, root, &attrs) && (attrs.all_event_masks & SubstructureRedirectMask);
}

static Display *x11Display(SDL_Window *win) {
    return SDL_GetPointerProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_X11_DISPLAY_POINTER, NULL);
}
#endif

static unsigned long x11WindowID(SDL_Window *win) {
#ifdef QUACK_X11
    return SDL_GetNumberProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_X11_WINDOW_NUMBER, 0);
#else
    return 0;
#endif
}

// Hand off a drag that began as a normal SDL press. This keeps snapping
// and dragging a maximized window under the window manager's control.
static int moveWindowX11(SDL_Window *win, int x, int y) {
#ifdef QUACK_X11
    Display *d = x11Display(win);
    if (d) {
        Window window = x11WindowID(win), root = DefaultRootWindow(d);
        // SDL can cache the global pointer across motion events on X11.
        Window child;
        int mx, my, wx, wy;
        unsigned int buttons;
        if (!XQueryPointer(d, window, &root, &child, &mx, &my, &wx, &wy, &buttons)) return 0;
        Atom move = XInternAtom(d, "_NET_WM_MOVERESIZE", True);
        if (!move || !(buttons & Button1Mask) || !hasWindowManager(d, root)) {
            XMoveWindow(d, window, mx-x, my-y);
            XFlush(d);
            return 0;
        }
        int left, top;
        SDL_GetWindowPosition(win, &left, &top);
        XEvent e = {0};
        e.xclient = (XClientMessageEvent){.type = ClientMessage, .window = window,
            .message_type = move, .format = 32, .data.l = {left+x, top+y, 8, Button1, 1}};
        XUngrabPointer(d, CurrentTime);
        XSendEvent(d, root, False, SubstructureRedirectMask | SubstructureNotifyMask, &e);
        XFlush(d);
        // The WM receives the physical release. End SDL's implicit capture too.
        e.xbutton = (XButtonEvent){.type = ButtonRelease, .display = d, .window = window,
            .root = root, .button = Button1, .x = x, .y = y};
        XPutBackEvent(d, &e);
        return 1;
    }
#endif
    return -1;
}

// Tell the window manager the user explicitly selected this window.
// Otherwise Mutter can leave a minimized editor demanding attention.
static void raiseProjectWindow(SDL_Window *win) {
#ifdef QUACK_X11
    Display *d = x11Display(win);
    if (d) {
        Window root = DefaultRootWindow(d);
        if (!hasWindowManager(d, root)) {
            // No window manager to handle activation.
            SDL_RaiseWindow(win);
            XSetInputFocus(d, x11WindowID(win), RevertToParent, CurrentTime);
            XFlush(d);
            return;
        }
        // Activation also unminimizes. SDL_RestoreWindow would undo a
        // maximized window's size in the process.
        XEvent e = {0};
        e.xclient.type = ClientMessage;
        e.xclient.window = x11WindowID(win);
        e.xclient.message_type = XInternAtom(d, "_NET_ACTIVE_WINDOW", False);
        e.xclient.format = 32;
        e.xclient.data.l[0] = 2; // EWMH window switcher
        e.xclient.data.l[1] = CurrentTime;
        XSendEvent(d, root, False, SubstructureRedirectMask | SubstructureNotifyMask, &e);
        XFlush(d);
        return;
    }
#endif
    if (SDL_GetWindowFlags(win) & SDL_WINDOW_MINIMIZED) SDL_RestoreWindow(win);
    SDL_RaiseWindow(win);
}

// Switch between the editor and welcome screen in one configure request.
// Separate moves and resizes can leave the WM waiting for the old size.
static void restoreProjectFrame(SDL_Window *win, SDL_Rect b) {
#ifdef QUACK_X11
    Display *d = x11Display(win);
    if (d) {
        int oldW, oldH;
        SDL_GetWindowSize(win, &oldW, &oldH);
        XMoveResizeWindow(d, x11WindowID(win), b.x, b.y, b.w, b.h);
        XFlush(d);
        if (oldW == b.w && oldH == b.h) return;

        // Let SDL observe ConfigureNotify without discarding queued input.
        // A tiling WM may choose another size or ignore the request entirely.
        struct pollfd fd = { .fd = ConnectionNumber(d), .events = POLLIN };
        Uint64 start = SDL_GetTicks();
        for (;;) {
            SDL_PumpEvents();
            int w, h;
            SDL_GetWindowSize(win, &w, &h);
            if (w != oldW || h != oldH) break;
            Uint64 elapsed = SDL_GetTicks() - start;
            if (elapsed >= 150 || poll(&fd, 1, 150 - elapsed) <= 0) break;
        }
        return;
    }
#endif
    SDL_SetWindowPosition(win, b.x, b.y);
    SDL_SetWindowSize(win, b.w, b.h);
    SDL_PumpEvents();
}

#define QUACK_XI_SCROLL 0x51455849u
#ifdef __linux__
#include <GL/glx.h>
#include <X11/Xatom.h>
#include <X11/extensions/XInput2.h>
#include <X11/extensions/sync.h>
#include <math.h>

typedef struct {
    Display *display;
    Window window;
    Atom protocols, syncRequest;
    XSyncCounter counter, extended, pending, ack;
    Uint64 requested;
    XSyncValue ready;
    int restoring;
    int opcode;
    XIDeviceInfo *devices;
    int count;
    Time motion_time;
    int axes;
    bool all_devices;
    SDL_WindowID id;
} QuackX11;

// EWMH synchronized resize. The WM sends a serial before ConfigureNotify.
// Let it display the new geometry only after the corresponding buffer swap.
static void installResizeSync(QuackX11 *s) {
    Display *d = s->display;
    int major, minor;
    if (!XSyncInitialize(d, &major, &minor)) return;
    XSyncValue zero;
    XSyncIntToValue(&zero, 0);
    s->counter = XSyncCreateCounter(d, zero);
    s->extended = XSyncCreateCounter(d, zero);
    XSyncCounter counters[] = {s->counter, s->extended};
    s->protocols = XInternAtom(d, "WM_PROTOCOLS", False);
    s->syncRequest = XInternAtom(d, "_NET_WM_SYNC_REQUEST", False);
    Atom property = XInternAtom(d, "_NET_WM_SYNC_REQUEST_COUNTER", False);
    XChangeProperty(d, s->window, property, XA_CARDINAL, 32, PropModeReplace,
                    (unsigned char *)counters, s->extended ? 2 : 1);
    XChangeProperty(d, s->window, s->protocols, XA_ATOM, 32, PropModeAppend,
                    (unsigned char *)&s->syncRequest, 1);
}

// A client-initiated resize gets no WM sync request. On Mutter the second
// counter holds the old frame while odd and releases the new one when even.
static void advanceProjectFrame(QuackX11 *s) {
    XSyncValue one;
    XSyncIntToValue(&one, 1);
    XSyncChangeCounter(s->display, s->extended, one);
}

static void beginProjectX11(QuackX11 *s) {
    if (!s || !s->extended || s->restoring || s->ack == s->extended) return;
    advanceProjectFrame(s);
    s->restoring = 1;
}

// GLX can return with the swap still queued. Releasing the resize counter
// then lets the compositor show the old buffer at the new size or origin.
static void finishResizeSwap(void) {
#ifdef GLX_OML_sync_control
    Display *d = glXGetCurrentDisplay();
    if (!d || !glXIsDirect(d, glXGetCurrentContext())) return;
    const char *extensions = glXQueryExtensionsString(d, DefaultScreen(d));
    if (!extensions || !SDL_strstr(extensions, "GLX_OML_sync_control")) return;
    PFNGLXWAITFORSBCOMLPROC wait = (PFNGLXWAITFORSBCOMLPROC)
        glXGetProcAddress((const GLubyte *)"glXWaitForSbcOML");
    int64_t ust, msc, sbc;
    if (wait) wait(d, glXGetCurrentDrawable(), 0, &ust, &msc, &sbc);
#endif
}

static void swapX11(QuackX11 *s, SDL_Window *win) {
    // The WM already paces synchronized resizes. Don't queue another
    // refresh between painting its new size and acknowledging the frame.
    int interval;
    bool immediate = s->ack && SDL_GL_GetSwapInterval(&interval) && interval &&
                     SDL_GL_SetSwapInterval(0);
    SDL_GL_SwapWindow(win);
    if (!s->ack && !s->restoring) return;
    finishResizeSwap();
    if (immediate) SDL_GL_SetSwapInterval(interval);
    if (s->restoring && s->ack != s->extended) advanceProjectFrame(s);
    if (s->ack) XSyncSetCounter(s->display, s->ack, s->ready);
    XFlush(s->display);
    s->restoring = 0;
    s->ack = None;
}

// Seed the native counters on entry. SDL's X11 path discards the first
// sample to establish its baseline and does not scroll during a core grab.
static void readScrollDevices(QuackX11 *s) {
    // The counters also change while scrolling over other applications.
    // Rebase from the server on entry, including each axis's signed increment.
    if (s->devices) XIFreeDeviceInfo(s->devices);
    s->devices = XIQueryDevice(s->display, XIAllDevices, &s->count);
    if (!s->devices) s->count = 0;
    s->axes = 0;
}

static XIDeviceInfo *scrollDevice(QuackX11 *s, int source) {
    for (int i = 0; i < s->count; i++)
        if (s->devices[i].deviceid == source) return &s->devices[i];
    return NULL;
}

static bool scrollMotion(QuackX11 *s, const XGenericEventCookie *cookie) {
    const XIValuatorState *v;
    int source, flags;
    float x, y;
    Time time;
    int raw = cookie->evtype == XI_RawMotion;
    if (raw) {
        // A core pointer grab replaces XI_Motion with integer wheel clicks.
        // SDL still receives raw motion on the root, even over other apps.
        if (!(SDL_GetMouseState(&x, &y) & SDL_BUTTON_LMASK) || !SDL_GetMouseFocus()) return true;
        const XIRawEvent *m = cookie->data;
        if (!m->sourceid) return true;
        source = m->sourceid;
        flags = m->flags;
        time = m->time;
        v = &m->valuators;
    } else {
        const XIDeviceEvent *m = cookie->data;
        if (m->event != s->window) return true;
        // With XIAllDevices, SDL processes the master for pointer motion
        // and the source device for scroll. Consume only the latter.
        if (s->all_devices && m->deviceid != m->sourceid) return true;
        x = m->event_x;
        y = m->event_y;
        source = m->sourceid;
        flags = m->flags;
        time = m->time;
        v = &m->valuators;
    }
    XIDeviceInfo *device = scrollDevice(s, source);
    if (!device) {
        readScrollDevices(s);
        return true;
    }
    bool scroll = false;
    double dx = 0, dy = 0;
    for (int i = 0; i < device->num_classes; i++) {
        if (device->classes[i]->type != XIScrollClass) continue;
        XIScrollClassInfo *axis = (XIScrollClassInfo *)device->classes[i];
        int n = axis->number;
        if (!axis->increment || n < 0 || n >= v->mask_len*8 || !XIMaskIsSet(v->mask,n)) continue;
        // Values are packed, with one double per set mask bit.
        int index = 0;
        for (int j = 0; j < n; j++) if (XIMaskIsSet(v->mask,j)) index++;
        for (int j = 0; j < device->num_classes; j++) {
            if (device->classes[j]->type != XIValuatorClass) continue;
            XIValuatorClassInfo *counter = (XIValuatorClassInfo *)device->classes[j];
            if (counter->number != n) continue;
            scroll = true;
            double value = v->values[index];
            // Raw relative axes report increments. Keep the cumulative
            // counter in sync so release doesn't replay the whole drag.
            if (raw && counter->mode == XIModeRelative) value += counter->value;
            double delta = (value - counter->value) / axis->increment;
            counter->value = value;
            if (!isfinite(delta)) break;
            if (axis->scroll_type == XIScrollTypeVertical) dy -= delta;
            else dx += delta;
            break;
        }
    }
    // Emulated motion belongs to a conventional wheel. Leave it to SDL.
    if (!scroll || (flags & XIPointerEmulated)) return true;
    if (dx || dy) {
        s->motion_time = time;
        s->axes = (dx ? 1 : 0) | (dy ? 2 : 0);
        SDL_Event event = {.wheel = {
            .type = SDL_EVENT_MOUSE_WHEEL, .windowID = s->id, .which = QUACK_XI_SCROLL,
            .x = dx, .y = dy, .mouse_x = x, .mouse_y = y,
        }};
        SDL_PushEvent(&event);
    }
    // A raw sample may already have advanced the counter to this value.
    // Never let SDL turn that same source motion into a second wheel event.
    return raw || !s->all_devices;
}

static bool duplicateWheel(QuackX11 *s, unsigned int button, Time time) {
    return button >= 4 && button <= 7 && time == s->motion_time &&
           (s->axes & (button <= 5 ? 2 : 1));
}

static bool SDLCALL hookX11(void *data, XEvent *x) {
    QuackX11 *s = data;
    if (s->counter && x->type == ClientMessage && x->xclient.window == s->window &&
        x->xclient.message_type == s->protocols && x->xclient.format == 32 &&
        (Atom)x->xclient.data.l[0] == s->syncRequest) {
        s->pending = s->extended && x->xclient.data.l[4] == 1 ? s->extended : s->counter;
        s->requested = ((Uint64)x->xclient.data.l[3] << 32) | (Uint32)x->xclient.data.l[2];
    } else if (s->pending && x->type == ConfigureNotify && x->xconfigure.window == s->window) {
        s->ack = s->pending;
        s->pending = None;
        Uint64 serial = s->requested;
        if (s->ack == s->extended) {
            // Extended sync marks an urgent frame with 4n+3 while drawing
            // and 4n+4 when complete. Mutter can then present it immediately.
            serial |= 3;
            XSyncValue drawing;
            XSyncIntsToValue(&drawing, (Uint32)serial, (Sint32)(serial >> 32));
            XSyncSetCounter(s->display, s->extended, drawing);
            serial++;
        }
        XSyncIntsToValue(&s->ready, (Uint32)serial, (Sint32)(serial >> 32));
        // Even a configure that leaves the size unchanged needs a frame.
        SDL_Event event = {.window = {.type = SDL_EVENT_WINDOW_EXPOSED, .windowID = s->id}};
        SDL_PushEvent(&event);
    }
    if (!s->opcode) return true;
    if (x->type == GenericEvent && x->xcookie.extension == s->opcode && x->xcookie.data) {
        if (x->xcookie.evtype == XI_Motion || x->xcookie.evtype == XI_RawMotion)
            return scrollMotion(s, &x->xcookie);
        if (x->xcookie.evtype == XI_ButtonPress) {
            XIDeviceEvent *m = x->xcookie.data;
            if (m->event == s->window && duplicateWheel(s, m->detail, m->time)) return false;
        }
    } else if (x->type == EnterNotify && x->xcrossing.window == s->window) {
        readScrollDevices(s);
    } else if (x->type == ButtonPress && x->xbutton.window == s->window) {
        return !duplicateWheel(s, x->xbutton.button, x->xbutton.time);
    }
    return true;
}

static void installScroll(QuackX11 *s) {
    Display *d = s->display;
    int opcode, first, error;
    if (!XQueryExtension(d, "XInputExtension", &opcode, &first, &error)) return;
    // Keep SDL's own event selection intact. Use its normal wheel path on
    // drivers where it does not subscribe to XI2 pointer motion.
    int n = 0;
    bool motion = false;
    XIEventMask *masks = XIGetSelectedEvents(d,s->window,&n);
    for (int i = 0; i < n; i++) {
        if (masks[i].mask_len*8 <= XI_Motion || !XIMaskIsSet(masks[i].mask, XI_Motion)) continue;
        if (masks[i].deviceid == XIAllDevices) s->all_devices = true;
        if (masks[i].deviceid == XIAllMasterDevices) motion = true;
    }
    XFree(masks);
    if (!motion && !s->all_devices) return;
    s->opcode = opcode;
    readScrollDevices(s);
}

static QuackX11 *installX11(SDL_Window *window) {
    Display *display = x11Display(window);
    if (!display) return NULL;
    QuackX11 *s = calloc(1,sizeof(*s));
    if (!s) return NULL;
    s->display = display;
    s->window = x11WindowID(window);
    s->id = SDL_GetWindowID(window);
    installResizeSync(s);
    installScroll(s);
    SDL_SetX11EventHook(hookX11, s);
    return s;
}

static void removeX11(QuackX11 *s) {
    if (!s) return;
    SDL_SetX11EventHook(NULL, NULL);
    if (s->counter) XSyncDestroyCounter(s->display, s->counter);
    if (s->extended) XSyncDestroyCounter(s->display, s->extended);
    if (s->devices) XIFreeDeviceInfo(s->devices);
    free(s);
}
#else
typedef struct { int opcode; } QuackX11;
static QuackX11 *installX11(SDL_Window *window) {return NULL;}
static void beginProjectX11(QuackX11 *s) {}
static void swapX11(QuackX11 *s, SDL_Window *win) {}
static void removeX11(QuackX11 *s) {}
#endif
