// Replay window and trackpad events without an X server.
#include <SDL.h>
#include <assert.h>

#ifdef SDL_VIDEO_DRIVER_X11
#include <SDL_syswm.h>
#include <X11/extensions/sync.h>

static Uint64 counters[3];
static Uint64 serial(XSyncValue v) {
    return ((Uint64)XSyncValueHigh32(v) << 32) | XSyncValueLow32(v);
}
#define XSyncChangeCounter(d, id, v) (counters[id] += serial(v))
#define XSyncSetCounter(d, id, v) (counters[id] = serial(v))
#define XFlush(d) ((void)0)
#endif

static Uint32 buttons;
#define SDL_GetMouseState(x, y) (*(x) = 300, *(y) = 100, buttons)
#define SDL_GetMouseFocus() 1
#include "../window_x11.h"

#ifdef SDL_VIDEO_DRIVER_X11
#include <X11/extensions/shape.h>

// Record the shape and opaque region sent to X11 across maximize/restore.
static int width, height, shape, reset, composited;
static unsigned long recordedOpaque[8];
#define SDL_GetWindowSize(win, w, h) (*(w) = width, *(h) = height)
#define SDL_GetDisplayBounds(i, screen) (-1)
#define SDL_GetWindowWMInfo(win, info) (*(info) = (SDL_SysWMinfo){.subsystem = SDL_SYSWM_X11}, SDL_TRUE)
#undef DefaultScreen
#define DefaultScreen(d) 0
#define XInternAtom(d, name, only) 1
#define XGetSelectionOwner(d, atom) composited
#define XChangeProperty(d, w, a, type, format, mode, data, n) SDL_memcpy(recordedOpaque, data, (n)*sizeof(*recordedOpaque))
#define XShapeQueryExtension(d, e, err) 1
#define XShapeCombineRectangles(d, w, kind, x, y, rows, n, op, order) (shape = kind, reset = 0)
#define XShapeCombineMask(d, w, kind, x, y, mask, op) (shape = kind, reset = 1)
#include "../window_corners.h"

static void testCorners(void) {
    Corners c = {0};
    composited = 1;
    width = 2021; height = 1191;
    updateCorners(NULL, &c, 15, 1);
    assert(c.mask && shape == ShapeInput && !reset && recordedOpaque[0] == 15);
    width = 2560; height = 1324;
    updateCorners(NULL, &c, 0, 1);
    assert(!c.mask && shape == ShapeInput && reset);
    assert(!recordedOpaque[0] && !recordedOpaque[1] && recordedOpaque[2] == width && recordedOpaque[3] == height);
    width = 2021; height = 1191;
    updateCorners(NULL, &c, 15, 1);
    assert(c.mask && shape == ShapeInput && !reset);

    // An opaque window may use a bounding shape only on bare X11.
    updateCorners(NULL, &(Corners){0}, 15, 0);
    assert(reset);
    composited = 0;
    updateCorners(NULL, &(Corners){0}, 15, 0);
    assert(shape == ShapeBounding && !reset);
}

static void testProjectFrame(void) {
    QuackX11 s = {.window = 7, .counter = 1, .extended = 2, .protocols = 3, .syncRequest = 4};
    beginProjectX11(&s);
    assert(counters[2] == 1);
    presentedX11(&s);
    presentedX11(&s);
    assert(counters[2] == 2 && counters[1] == 0);

    // The WM may request a resize during project restore. An extended
    // acknowledgement must always release the frame, even across a carry.
    SDL_SysWMmsg msg = {.subsystem = SDL_SYSWM_X11};
    XEvent *x = &msg.msg.x11.event;
    for (int extended = 0; extended <= 1; extended++) {
        if (extended) beginProjectX11(&s);
        SDL_Event e = {.syswm = {.type = SDL_SYSWMEVENT, .msg = &msg}};
        x->xclient = (XClientMessageEvent){.type = ClientMessage, .window = s.window,
            .message_type = s.protocols, .format = 32, .data.l = {s.syncRequest, 0, -1, 0, extended}};
        assert(!filterX11(&s, &e));
        x->xconfigure = (XConfigureEvent){.type = ConfigureNotify, .window = s.window};
        assert(filterX11(&s, &e) && e.type == SDL_WINDOWEVENT);
        assert(counters[2] == (extended ? 3 : 2));
        presentedX11(&s);
        assert(counters[1] == 0xffffffffu);
        assert(counters[2] == (extended ? 0x100000000ULL : 2));
    }
}
#endif

int main(void) {
#ifdef SDL_VIDEO_DRIVER_X11
    testCorners();
    testProjectFrame();
    XIValuatorClassInfo counter = {.type = XIValuatorClass, .number = 3, .mode = XIModeRelative};
    XIScrollClassInfo axis = {.type = XIScrollClass, .number = 3,
                              .scroll_type = XIScrollTypeVertical, .increment = -8};
    XIAnyClassInfo *classes[] = {(XIAnyClassInfo *)&axis, (XIAnyClassInfo *)&counter};
    XIDeviceInfo device = {.deviceid = 10, .classes = classes, .num_classes = 2};
    QuackX11 s = {.opcode = 131, .window = 1, .devices = &device, .count = 1};
    SDL_SysWMmsg msg = {.subsystem = SDL_SYSWM_X11};
    SDL_Event native = {.syswm = {.type = SDL_SYSWMEVENT, .msg = &msg}};
    unsigned char mask = 1 << 3;
    double value = -1;
    XIValuatorState axes = {.mask_len = 1, .mask = &mask, .values = &value};
    XIRawEvent raw = {.sourceid = 10, .valuators = axes};
    XIDeviceEvent motion = {.sourceid = 10, .event = s.window, .valuators = axes};
    XEvent *x = &msg.msg.x11.event;
    XGenericEventCookie cookie = {.type = GenericEvent, .extension = s.opcode,
                                  .evtype = XI_RawMotion, .data = &raw};

    // Outside a drag only normal XI_Motion may consume the scroll sample.
    x->xcookie = cookie;
    SDL_Event e = native;
    assert(!filterX11(&s, &e) && counter.value == 0);
    buttons = SDL_BUTTON_LMASK;
    for (int i = 1; i <= 10; i++) {
        raw.time = i;
        x->xcookie = cookie;
        e = native;
        assert(filterX11(&s, &e) && e.type == SDL_MOUSEWHEEL && e.wheel.preciseY == -0.125f);
        if (i == 8) {
            // The server also emits a whole wheel click at the notch.
            x->xbutton = (XButtonEvent){.type = ButtonPress, .window = s.window,
                                        .button = 5, .time = raw.time};
            e = native;
            assert(!filterX11(&s, &e));
            e.type = SDL_MOUSEWHEEL;
            assert(!filterX11(&s, &e));
        }
    }

    // The first normal event after release reports the cumulative value.
    buttons = 0;
    value = -11;
    x->xcookie = cookie;
    x->xcookie.evtype = XI_Motion;
    x->xcookie.data = &motion;
    e = native;
    assert(filterX11(&s, &e) && e.wheel.preciseY == -0.125f);
#endif
    return 0;
}
