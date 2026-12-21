#if defined(SDL_VIDEO_DRIVER_X11)
#include <SDL_syswm.h>
#include <poll.h>
#endif

static unsigned long x11WindowID(SDL_Window *win) {
#if defined(SDL_VIDEO_DRIVER_X11)
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (SDL_GetWindowWMInfo(win, &info) && info.subsystem == SDL_SYSWM_X11)
        return info.info.x11.window;
#endif
    return 0;
}

// Hand off a drag that began as a normal SDL press. This keeps snapping
// and dragging a maximized window under the window manager's control.
static int moveWindowX11(SDL_Window *win, int x, int y) {
#if defined(SDL_VIDEO_DRIVER_X11)
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (SDL_GetWindowWMInfo(win, &info) && info.subsystem == SDL_SYSWM_X11) {
        Display *d = info.info.x11.display;
        Window window = info.info.x11.window, root = DefaultRootWindow(d);
        // SDL can cache the global pointer across motion events on X11.
        Window child;
        int mx, my, wx, wy;
        unsigned int buttons;
        if (!XQueryPointer(d, window, &root, &child, &mx, &my, &wx, &wy, &buttons)) return 0;
        Atom move = XInternAtom(d, "_NET_WM_MOVERESIZE", True);
        if (!move || !(buttons & Button1Mask)) {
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
#if defined(SDL_VIDEO_DRIVER_X11)
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (SDL_GetWindowWMInfo(win, &info) && info.subsystem == SDL_SYSWM_X11) {
        Display *d = info.info.x11.display;
        Window root = DefaultRootWindow(d);
        XWindowAttributes attrs;
        if (XGetWindowAttributes(d, root, &attrs) && !(attrs.all_event_masks & SubstructureRedirectMask)) {
            // No window manager to handle activation.
            SDL_RaiseWindow(win);
            SDL_SetWindowInputFocus(win);
            return;
        }
        // Activation also unminimizes. SDL_RestoreWindow would undo a
        // maximized window's size in the process.
        XEvent e = {0};
        e.xclient.type = ClientMessage;
        e.xclient.window = info.info.x11.window;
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

// Restore the project in one configure request. Separate move and resize
// requests can leave the WM waiting for a frame at the welcome window size.
static void restoreProjectFrame(SDL_Window *win, SDL_Rect b) {
#if defined(SDL_VIDEO_DRIVER_X11)
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (SDL_GetWindowWMInfo(win, &info) && info.subsystem == SDL_SYSWM_X11) {
        Display *d = info.info.x11.display;
        int oldW, oldH;
        SDL_GetWindowSize(win, &oldW, &oldH);
        XMoveResizeWindow(d, info.info.x11.window, b.x, b.y, b.w, b.h);
        XFlush(d);
        if (oldW == b.w && oldH == b.h) return;

        // Let SDL observe ConfigureNotify without discarding queued input.
        // A tiling WM may choose another size or ignore the request entirely.
        struct pollfd fd = { .fd = ConnectionNumber(d), .events = POLLIN };
        Uint32 start = SDL_GetTicks();
        for (;;) {
            SDL_PumpEvents();
            int w, h;
            SDL_GetWindowSize(win, &w, &h);
            if (w != oldW || h != oldH) break;
            Uint32 elapsed = SDL_GetTicks() - start;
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
#if defined(__linux__) && defined(SDL_VIDEO_DRIVER_X11)
#include <X11/Xatom.h>
#include <X11/extensions/XInput2.h>
#include <X11/extensions/sync.h>
#include <math.h>

typedef struct {
    Display *display;
    Window window;
    Atom protocols, syncRequest;
    XSyncCounter counter, extended, pending, ack;
    XSyncValue requested, ready;
    int restoring;
    int opcode;
    XIDeviceInfo *devices;
    int count;
    Time motion_time;
    int axes, skip_wheel;
} QuackX11;

// EWMH synchronized resize. The WM sends a serial before ConfigureNotify.
// Let it display the new geometry only after the corresponding buffer swap.
static void installResizeSync(QuackX11 *s, int welcome) {
    Display *d = s->display;
    int major, minor;
    if (!XSyncInitialize(d, &major, &minor)) return;
    XSyncValue zero;
    XSyncIntToValue(&zero, 0);
    s->counter = XSyncCreateCounter(d, zero);
    if (welcome) s->extended = XSyncCreateCounter(d, zero);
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
    if (!s || !s->extended || s->restoring) return;
    advanceProjectFrame(s);
    s->restoring = 1;
}

static void presentedX11(QuackX11 *s) {
    if (!s || (!s->ack && !s->restoring)) return;
    if (s->restoring && s->ack != s->extended) advanceProjectFrame(s);
    if (s->ack) XSyncSetCounter(s->display, s->ack, s->ready);
    XFlush(s->display);
    s->restoring = 0;
    s->ack = None;
}

// SDL2 on X11 translates the compatibility buttons 4-7 into whole wheel
// clicks. Read XI2's scroll axes while the native event cookie is still live.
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

static int scrollMotion(QuackX11 *s, const XGenericEventCookie *cookie, SDL_Event *event) {
    const XIValuatorState *v;
    int source, flags, x, y;
    Time time;
    int raw = cookie->evtype == XI_RawMotion;
    if (raw) {
        // A core pointer grab replaces XI_Motion with integer wheel clicks.
        // SDL still receives raw motion on the root, even over other apps.
        if (!(SDL_GetMouseState(&x, &y) & SDL_BUTTON_LMASK) || !SDL_GetMouseFocus()) return 0;
        const XIRawEvent *m = cookie->data;
        if (!m->sourceid) return 0;
        source = m->sourceid;
        flags = m->flags;
        time = m->time;
        v = &m->valuators;
    } else {
        const XIDeviceEvent *m = cookie->data;
        if (m->event != s->window) return 0;
        x = (int)m->event_x;
        y = (int)m->event_y;
        source = m->sourceid;
        flags = m->flags;
        time = m->time;
        v = &m->valuators;
    }
    XIDeviceInfo *device = scrollDevice(s, source);
    if (!device) {
        readScrollDevices(s);
        return 0;
    }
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
    // A legacy wheel can itself generate emulated XI motion. Let SDL handle it.
    if ((flags & XIPointerEmulated) || (!dx && !dy)) return 0;
    s->motion_time = time;
    s->axes = (dx ? 1 : 0) | (dy ? 2 : 0);
    event->wheel = (SDL_MouseWheelEvent){
        .type = SDL_MOUSEWHEEL, .timestamp = event->common.timestamp,
        .which = QUACK_XI_SCROLL, .preciseX = (float)dx, .preciseY = (float)dy,
#if SDL_VERSION_ATLEAST(2,26,0)
        .mouseX = x, .mouseY = y,
#endif
    };
    return 1;
}

static int SDLCALL filterX11(void *data, SDL_Event *event) {
    QuackX11 *s = data;
    if (event->type == SDL_MOUSEWHEEL && s->skip_wheel) {
        s->skip_wheel = 0;
        return 0;
    }
    if (event->type != SDL_SYSWMEVENT) return 1;
    SDL_SysWMmsg *msg = event->syswm.msg;
    if (msg->subsystem != SDL_SYSWM_X11) return 0;
    XEvent *x = &msg->msg.x11.event;
    if (s->counter && x->type == ClientMessage && x->xclient.window == s->window &&
        x->xclient.message_type == s->protocols && x->xclient.format == 32 &&
        (Atom)x->xclient.data.l[0] == s->syncRequest) {
        s->pending = s->extended && x->xclient.data.l[4] == 1 ? s->extended : s->counter;
        Uint64 serial = ((Uint64)x->xclient.data.l[3] << 32) | (Uint32)x->xclient.data.l[2];
        // A resize can start while the project frame is still held.
        if (s->pending == s->extended) serial += serial & 1;
        XSyncIntsToValue(&s->requested, (Uint32)serial, (Sint32)(serial >> 32));
    } else if (s->pending && x->type == ConfigureNotify && x->xconfigure.window == s->window) {
        s->ready = s->requested;
        s->ack = s->pending;
        s->pending = None;
        // Even a configure that leaves the size unchanged needs a frame.
        event->window = (SDL_WindowEvent){.type = SDL_WINDOWEVENT, .event = SDL_WINDOWEVENT_EXPOSED};
        return 1;
    }
    if (!s->opcode) return 0;
    if (x->type == GenericEvent && x->xcookie.extension == s->opcode && x->xcookie.data &&
        (x->xcookie.evtype == XI_Motion || x->xcookie.evtype == XI_RawMotion)) {
        return scrollMotion(s, &x->xcookie, event);
    }
    if (x->type == EnterNotify && x->xcrossing.window == s->window) {
        readScrollDevices(s);
    } else if (x->type == ButtonPress && x->xbutton.window == s->window) {
        // Xorg sends a matching compatibility click with the same server
        // timestamp after the motion. Suppress only that axis's duplicate.
        unsigned int b = x->xbutton.button;
        s->skip_wheel = b >= 4 && b <= 7 && x->xbutton.time == s->motion_time &&
                        (s->axes & (b <= 5 ? 2 : 1));
    }
    return 0;
}

static void installScroll(QuackX11 *s) {
    Display *d = s->display;
    int opcode, first, error;
    if (!XQueryExtension(d, "XInputExtension", &opcode, &first, &error)) return;
    // Keep SDL's own event selection intact. Use its normal wheel path on
    // drivers where it does not subscribe to XI2 pointer motion.
    int n = 0, motion = 0;
    XIEventMask *masks = XIGetSelectedEvents(d,s->window,&n);
    for (int i = 0; i < n; i++)
        if (masks[i].deviceid == XIAllMasterDevices && masks[i].mask_len*8 > XI_Motion &&
            XIMaskIsSet(masks[i].mask,XI_Motion)) motion = 1;
    XFree(masks);
    if (!motion) return;
    s->opcode = opcode;
    readScrollDevices(s);
}

static QuackX11 *installX11(SDL_Window *window, _Bool welcome) {
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (!SDL_GetWindowWMInfo(window,&info) || info.subsystem != SDL_SYSWM_X11) return NULL;
    QuackX11 *s = calloc(1,sizeof(*s));
    if (!s) return NULL;
    s->display = info.info.x11.display;
    s->window = info.info.x11.window;
    installResizeSync(s, welcome);
    installScroll(s);
    SDL_SetEventFilter(filterX11,s);
    SDL_EventState(SDL_SYSWMEVENT,SDL_ENABLE);
    return s;
}

static void removeX11(QuackX11 *s) {
    if (!s) return;
    SDL_EventState(SDL_SYSWMEVENT,SDL_DISABLE);
    SDL_SetEventFilter(NULL,NULL);
    if (s->counter) XSyncDestroyCounter(s->display, s->counter);
    if (s->extended) XSyncDestroyCounter(s->display, s->extended);
    if (s->devices) XIFreeDeviceInfo(s->devices);
    free(s);
}
#else
typedef struct { int opcode; } QuackX11;
static QuackX11 *installX11(SDL_Window *window, _Bool welcome) {return NULL;}
static void beginProjectX11(QuackX11 *s) {}
static void presentedX11(QuackX11 *s) {}
static void removeX11(QuackX11 *s) {}
#endif
