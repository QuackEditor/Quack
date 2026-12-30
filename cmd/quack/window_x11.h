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

// Tag synthetic SDL wheel events and keep the XI2 source in the low 16 bits.
#define QUACK_XI_SCROLL 0x51450000u
#ifdef __linux__
#include <GL/glx.h>
#include <X11/Xatom.h>
#include <X11/extensions/XInput2.h>
#include <X11/extensions/sync.h>
#include <math.h>

typedef struct {
    GLXDrawable window;
    GLXPixmap drawable[2];
    Pixmap pixels[2];
    int current;
    GC gc;
    int capacityW, capacityH, w, h;
} ResizePixmap;

typedef struct {
    Display *display;
    Window window;
    Atom protocols, syncRequest;
    XSyncCounter counter, extended, pending, ack;
    Uint64 requested;
    XSyncValue ready;
    int restoring;
    ResizePixmap resize;
    int opcode;
    XIDeviceInfo *devices;
    int count;
    Time motion_time;
    int axes, motion_source;
    bool all_devices;
    SDL_WindowID id;
} QuackX11;

// Resizing a GLX window can allocate a new back buffer for every pointer
// motion. During a drag, keep the same GL context and draw into pixmaps
// with room to grow. The viewport and the copy stay at native resolution.
static void endResizeX11(QuackX11 *s) {
    ResizePixmap *p = &s->resize;
    if (!p->window) return;
    Display *d = s->display;
    if (glXGetCurrentDrawable() != p->window) {
        glXMakeCurrent(d, p->window, glXGetCurrentContext());
        glDrawBuffer(GL_BACK);
    }
    for (int i = 0; i < 2; i++) {
        if (p->drawable[i]) glXDestroyPixmap(d, p->drawable[i]);
        if (p->pixels[i]) XFreePixmap(d, p->pixels[i]);
    }
    if (p->gc) XFreeGC(d, p->gc);
    *p = (ResizePixmap){0};
}

static bool startResizeX11(QuackX11 *s, int w, int h) {
    Display *d = s->display;
    GLXContext ctx = glXGetCurrentContext();
    if (!ctx || glXGetCurrentDisplay() != d || !glXIsDirect(d, ctx)) return false;
    int id, screen, count, types;
    if (glXQueryContext(d, ctx, GLX_FBCONFIG_ID, &id) || id <= 0 ||
        glXQueryContext(d, ctx, GLX_SCREEN, &screen)) return false;
    GLXFBConfig *configs = glXChooseFBConfig(d, screen,
        (int[]){GLX_FBCONFIG_ID, id, None}, &count);
    if (!configs) return false;
    GLXFBConfig config = count ? configs[0] : NULL;
    XFree(configs);
    XWindowAttributes attr;
    if (!config || glXGetFBConfigAttrib(d, config, GLX_DRAWABLE_TYPE, &types) ||
        !(types & GLX_PIXMAP_BIT) || !XGetWindowAttributes(d, s->window, &attr)) return false;

    ResizePixmap *p = &s->resize;
    p->window = glXGetCurrentDrawable();
    p->capacityW = (w + 511) & ~511;
    p->capacityH = (h + 511) & ~511;
    p->gc = XCreateGC(d, s->window, GCGraphicsExposures,
                      &(XGCValues){.graphics_exposures = False});
    // Alternating targets lets the GPU finish the previous copy while
    // we submit this frame. A single target can stall inside glFlush.
    for (int i = 0; i < 2; i++) {
        p->pixels[i] = XCreatePixmap(d, s->window, p->capacityW, p->capacityH, attr.depth);
        if (p->pixels[i]) p->drawable[i] = glXCreatePixmap(d, config, p->pixels[i], NULL);
        if (!p->gc || !p->drawable[i]) {
            endResizeX11(s);
            return false;
        }
    }
    return true;
}

static void resizeFrameX11(QuackX11 *s, int w, int h) {
    ResizePixmap *p = &s->resize;
    // Keep the targets across an incidental repaint at the same size.
    if (s->restoring || (!s->ack && (w != p->w || h != p->h)) || w <= 0 || h <= 0) {
        endResizeX11(s);
        return;
    }
    if (w > p->capacityW || h > p->capacityH) {
        endResizeX11(s);
        if (!startResizeX11(s, w, h)) return;
    } else {
        p->current ^= 1;
    }
    if (!glXMakeCurrent(s->display, p->drawable[p->current], glXGetCurrentContext())) {
        endResizeX11(s);
        return;
    }
    glDrawBuffer(GL_FRONT);
    p->w = w;
    p->h = h;
}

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

static void swapResizeX11(QuackX11 *s, SDL_Window *win) {
    // The WM already paces synchronized resizes. Don't queue another
    // refresh between painting its new size and acknowledging the frame.
    int interval;
    bool immediate = s->ack && SDL_GL_GetSwapInterval(&interval) && interval &&
                     SDL_GL_SetSwapInterval(0);
    SDL_GL_SwapWindow(win);
    finishResizeSwap();
    if (immediate) SDL_GL_SetSwapInterval(interval);
}

// A newer ConfigureNotify can arrive while the GPU is busy. Inspect the
// last queued size without consuming events or reordering WM sync requests.
// The X11 event pump will deliver them to SDL on the next iteration.
static Bool queuedSizeX11(Display *d, XEvent *event, XPointer data) {
    XConfigureEvent *latest = (XConfigureEvent *)data;
    if (event->type == ConfigureNotify && event->xconfigure.window == latest->window)
        *latest = event->xconfigure;
    return False;
}

static bool outdatedResizeX11(QuackX11 *s) {
    if (!XEventsQueued(s->display, QueuedAfterReading)) return false;
    XConfigureEvent latest = {.window = s->window};
    XEvent unused;
    XCheckIfEvent(s->display, &unused, queuedSizeX11, (XPointer)&latest);
    return latest.type == ConfigureNotify &&
           (latest.width != s->resize.w || latest.height != s->resize.h);
}

static void swapX11(QuackX11 *s, SDL_Window *win) {
    ResizePixmap *p = &s->resize;
    if (p->window) {
        // GL's viewport starts at the bottom left. Queue the copy and
        // completion counter on the same connection in that order.
        glFlush();
        glXWaitGL();
        // Keep the frame held. Acknowledging a partial copy would put
        // the old right edge (including the minimap) inside the new one.
        if (outdatedResizeX11(s)) return;
        XCopyArea(s->display, p->pixels[p->current], s->window, p->gc,
                  0, p->capacityH - p->h, p->w, p->h, 0, 0);
    } else if (s->ack || s->restoring) {
        swapResizeX11(s, win);
    } else {
        SDL_GL_SwapWindow(win);
        return;
    }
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
        s->motion_source = source;
        s->axes = (dx ? 1 : 0) | (dy ? 2 : 0);
        SDL_Event event = {.wheel = {
            .type = SDL_EVENT_MOUSE_WHEEL, .windowID = s->id, .which = QUACK_XI_SCROLL | (Uint16)source,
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
        // A slave switch only changes which device drives the master.
        // Querying counters on that transition could swallow the first tick.
        if (x->xcookie.evtype == XI_HierarchyChanged ||
            (x->xcookie.evtype == XI_DeviceChanged &&
             ((XIDeviceChangedEvent *)x->xcookie.data)->reason == XIDeviceChange)) {
            readScrollDevices(s);
            return true;
        }
        if (x->xcookie.evtype == XI_Motion || x->xcookie.evtype == XI_RawMotion)
            return scrollMotion(s, &x->xcookie);
        if (x->xcookie.evtype == XI_ButtonPress) {
            XIDeviceEvent *m = x->xcookie.data;
            if (m->event == s->window && m->sourceid == s->motion_source &&
                duplicateWheel(s, m->detail, m->time)) return false;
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
    unsigned char bits[XIMaskLen(XI_HierarchyChanged)] = {0};
    XIEventMask changes = {XIAllDevices, sizeof(bits), bits};
    XIEventMask *masks = XIGetSelectedEvents(d, s->window, &n);
    for (int i = 0; i < n; i++) {
        // XISelectEvents replaces the mask for this device on the window.
        if (masks[i].deviceid == XIAllDevices) {
            if (masks[i].mask_len >= changes.mask_len) changes = masks[i];
            else SDL_memcpy(bits, masks[i].mask, masks[i].mask_len);
        }
        if (masks[i].mask_len*8 <= XI_Motion || !XIMaskIsSet(masks[i].mask, XI_Motion)) continue;
        if (masks[i].deviceid == XIAllDevices) s->all_devices = true;
        if (masks[i].deviceid == XIAllMasterDevices) motion = true;
    }
    if (motion || s->all_devices) {
        XISetMask(changes.mask, XI_HierarchyChanged);
        XISetMask(changes.mask, XI_DeviceChanged);
        XISelectEvents(d, s->window, &changes, 1);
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

// Start the window manager's work while the GL thread prepares shaders.
// SDL_ShowWindow will check the map state, pump configure/focus events and
// apply pending window state before we use the drawable size.
static void beginShowX11(QuackX11 *s) {
    XMapRaised(s->display, s->window);
    XFlush(s->display);
}

static void removeX11(QuackX11 *s) {
    if (!s) return;
    endResizeX11(s);
    SDL_SetX11EventHook(NULL, NULL);
    if (s->counter) XSyncDestroyCounter(s->display, s->counter);
    if (s->extended) XSyncDestroyCounter(s->display, s->extended);
    if (s->devices) XIFreeDeviceInfo(s->devices);
    free(s);
}
#else
typedef struct { int opcode; } QuackX11;
static QuackX11 *installX11(SDL_Window *window) {return NULL;}
static void resizeFrameX11(QuackX11 *s, int w, int h) {}
static void endResizeX11(QuackX11 *s) {}
static void beginProjectX11(QuackX11 *s) {}
static void swapX11(QuackX11 *s, SDL_Window *win) {}
static void beginShowX11(QuackX11 *s) {}
static void removeX11(QuackX11 *s) {}
#endif
