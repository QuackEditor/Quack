// Replay window and trackpad events without an X server.
#include <SDL3/SDL.h>
#include <stdlib.h>
#include <assert.h>

#include <X11/Xlib.h>
#include <X11/extensions/sync.h>
#include <GL/glx.h>

static Uint64 counters[3];
static Uint64 serial(XSyncValue v) {
    return ((Uint64)XSyncValueHigh32(v) << 32) | XSyncValueLow32(v);
}
#define XSyncChangeCounter(d, id, v) (counters[id] += serial(v))
#define XSyncSetCounter(d, id, v) (counters[id] = serial(v))
#define XFlush(d) ((void)0)

// A queued GLX swap must finish while the compositor still holds the old frame.
static int projectSwaps;
static Bool waitForSwap(Display *d, GLXDrawable drawable, int64_t target,
                        int64_t *ust, int64_t *msc, int64_t *sbc) {
    assert(drawable == 7 && target == 0 && (counters[2] & 1));
    projectSwaps++;
    return True;
}
#define glXGetCurrentDisplay() ((Display *)1)
#define glXIsDirect(d, ctx) True
#define glXQueryExtensionsString(d, screen) "GLX_OML_sync_control"
#define glXGetProcAddress(name) waitForSwap
#define glXGetCurrentDrawable() 7

static Uint32 buttons;
#define SDL_GetMouseState(x, y) (*(x) = 300, *(y) = 100, buttons)
#define SDL_GetMouseFocus() 1
#include "../window_x11.h"
#undef glXGetProcAddress
#undef glXQueryExtensionsString

typedef void Frame;
typedef void QuackTouchpad;
#define frameHit(win, p, frame) SDL_HITTEST_NORMAL
#include "../input.h"
#include <X11/extensions/shape.h>

// Record the shape and opaque region sent to X11 across maximize/restore.
static int width, height, shape, reset, composited;
static unsigned long recordedOpaque[8];
#define SDL_GetWindowSize(win, w, h) (*(w) = width, *(h) = height)
#define SDL_GetDisplayBounds(i, screen) false
#define x11Display(win) ((Display *)1)
#define x11WindowID(win) 1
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
    prepareCornerResize(NULL, &c, 2400, 1300);
    assert(!reset);

    // An opaque window may use a bounding shape only on bare X11.
    updateCorners(NULL, &(Corners){0}, 15, 0);
    assert(reset);
    composited = 0;
    c = (Corners){0};
    updateCorners(NULL, &c, 15, 0);
    assert(shape == ShapeBounding && !reset);
    prepareCornerResize(NULL, &c, 2400, 1300);
    assert(shape == ShapeBounding && reset);
    // A window manager may reject the resize and keep the original bounds.
    updateCorners(NULL, &c, 15, 0);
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
    XEvent native = {0};
    XEvent *x = &native;
    for (int extended = 0; extended <= 1; extended++) {
        if (extended) beginProjectX11(&s);
        x->xclient = (XClientMessageEvent){.type = ClientMessage, .window = s.window,
            .message_type = s.protocols, .format = 32, .data.l = {s.syncRequest, 0, -1, 0, extended}};
        assert(hookX11(&s, x));
        x->xconfigure = (XConfigureEvent){.type = ConfigureNotify, .window = s.window};
        assert(hookX11(&s, x));
        Input input = pollInput(1, NULL, NULL, NULL);
        assert(input.kind == QUACK_WINDOW && input.button == SDL_EVENT_WINDOW_EXPOSED);
        assert(counters[2] == (extended ? 3 : 2));
        presentedX11(&s);
        assert(counters[1] == 0xffffffffu);
        assert(counters[2] == (extended ? 0x100000000ULL : 2));
    }
#ifdef GLX_OML_sync_control
    // Neither an ordinary redraw nor a WM-only resize should wait for GLX.
    assert(projectSwaps == 2);
#endif
}

static void testSDLInput(void) {
    SDL_Event e = {.wheel = {
        .type = SDL_EVENT_MOUSE_WHEEL, .timestamp = SDL_MS_TO_NS(1234),
        .x = -0.125f, .y = 0.03125f, .direction = SDL_MOUSEWHEEL_FLIPPED,
        .mouse_x = 18, .mouse_y = 32,
    }};
    assert(SDL_PushEvent(&e));
    Input input = pollInput(1, NULL, NULL, NULL);
    assert(input.kind == SDL_EVENT_MOUSE_WHEEL && input.wheelTime == 1234);
    assert(input.scrollX == 0.125f && input.scrollY == -0.03125f);
    assert(input.x == 18 && input.y == 32);
    // SDL3 text input has no fixed limit. Preserve a whole IME commit.
    const char *text = "1234567890123456789012345678901234567890123456789012345678901234567890あ";
    e = (SDL_Event){.text = {.type = SDL_EVENT_TEXT_INPUT, .text = text}};
    assert(SDL_PushEvent(&e));
    input = pollInput(1, NULL, NULL, NULL);
    assert(input.kind == SDL_EVENT_TEXT_INPUT && SDL_strcmp(input.text, text) == 0);
}

static void testScroll(void) {
    XIValuatorClassInfo counter = {.type = XIValuatorClass, .number = 3, .mode = XIModeRelative};
    XIScrollClassInfo axis = {.type = XIScrollClass, .number = 3,
                              .scroll_type = XIScrollTypeVertical, .increment = -8};
    XIAnyClassInfo *classes[] = {(XIAnyClassInfo *)&axis, (XIAnyClassInfo *)&counter};
    XIDeviceInfo device = {.deviceid = 10, .classes = classes, .num_classes = 2};
    QuackX11 s = {.opcode = 131, .window = 1, .devices = &device, .count = 1};
    XEvent native = {0};
    unsigned char mask = 1 << 3;
    double value = -1;
    XIValuatorState axes = {.mask_len = 1, .mask = &mask, .values = &value};
    XIRawEvent raw = {.sourceid = 10, .valuators = axes};
    XIDeviceEvent motion = {.deviceid = 10, .sourceid = 10, .event = s.window, .valuators = axes};
    XEvent *x = &native;
    XGenericEventCookie cookie = {.type = GenericEvent, .extension = s.opcode,
                                  .evtype = XI_RawMotion, .data = &raw};

    // Outside a drag only normal XI_Motion may consume the scroll sample.
    x->xcookie = cookie;
    assert(hookX11(&s, x) && counter.value == 0);
    assert(!SDL_HasEvent(SDL_EVENT_MOUSE_WHEEL));
    buttons = SDL_BUTTON_LMASK;
    for (int i = 1; i <= 10; i++) {
        raw.time = i;
        x->xcookie = cookie;
        assert(hookX11(&s, x));
        Input e = pollInput(1, NULL, NULL, NULL);
        assert(e.kind == SDL_EVENT_MOUSE_WHEEL && e.continuous && e.scrollY == -0.125f);
        assert(e.x == 300 && e.y == 100);
        if (i == 8) {
            // Suppress only the matching compatibility notch.
            x->xbutton = (XButtonEvent){.type = ButtonPress, .window = s.window,
                                        .button = 5, .time = raw.time};
            assert(!hookX11(&s, x));
            x->xbutton.button = 6;
            assert(hookX11(&s, x));
            motion.detail = 5;
            motion.time = raw.time;
            x->xcookie = cookie;
            x->xcookie.evtype = XI_ButtonPress;
            x->xcookie.data = &motion;
            assert(!hookX11(&s, x));
            motion.time++;
            assert(hookX11(&s, x));
        }
    }

    // SDL3 receives master and source motion. Forward pointer motion,
    // suppress the duplicate from the raw drag and count the next step once.
    buttons = 0;
    s.all_devices = 1;
    value = -10;
    x->xcookie = cookie;
    x->xcookie.evtype = XI_Motion;
    x->xcookie.data = &motion;
    assert(!hookX11(&s, x));
    assert(!SDL_HasEvent(SDL_EVENT_MOUSE_WHEEL));
    value = -11;
    motion.deviceid = 2;
    assert(hookX11(&s, x));
    assert(!SDL_HasEvent(SDL_EVENT_MOUSE_WHEEL));
    motion.deviceid = 10;
    assert(!hookX11(&s, x));
    Input e = pollInput(1, NULL, NULL, NULL);
    assert(e.kind == SDL_EVENT_MOUSE_WHEEL && e.scrollY == -0.125f);
    value = -19;
    assert(!hookX11(&s, x));
    e = pollInput(1, NULL, NULL, NULL);
    assert(e.kind == SDL_EVENT_MOUSE_WHEEL && e.continuous && e.scrollY == -1);
    motion.flags = XIPointerEmulated;
    value = -27;
    assert(hookX11(&s, x));
    assert(!SDL_HasEvent(SDL_EVENT_MOUSE_WHEEL));
}

int main(void) {
    assert(SDL_Init(SDL_INIT_EVENTS));
    testCorners();
    testProjectFrame();
    testSDLInput();
    testScroll();
    SDL_Quit();
    return 0;
}
