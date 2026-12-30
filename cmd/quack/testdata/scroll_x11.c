// Replay window and trackpad events without an X server.
#include <SDL3/SDL.h>
#include <stdlib.h>
#include <assert.h>

#include <X11/Xlib.h>
#include <X11/extensions/sync.h>
#include <GL/glx.h>

static Uint64 counters[3];
static Uint64 counterValue(XSyncValue v) {
    return ((Uint64)XSyncValueHigh32(v) << 32) | XSyncValueLow32(v);
}
#define XSyncChangeCounter(d, id, v) (counters[id] += counterValue(v))
#define XSyncSetCounter(d, id, v) (counters[id] = counterValue(v))
#define XFlush(d) ((void)0)

// Record both the interval at submission and the counters at completion.
static int testInterval = 1, swappedAt, waits;
static Uint64 atSwap[3];
#define SDL_GL_GetSwapInterval(p) (*(p) = testInterval, true)
#define SDL_GL_SetSwapInterval(n) (testInterval = (n), true)
#define SDL_GL_SwapWindow(win) (swappedAt = testInterval, SDL_memcpy(atSwap, counters, sizeof(counters)))
static Bool waitForSwap(Display *d, GLXDrawable drawable, int64_t target,
                        int64_t *ust, int64_t *msc, int64_t *sbc) {
    assert(drawable == 7 && target == 0);
    assert(!SDL_memcmp(counters, atSwap, sizeof(counters)));
    waits++;
    return True;
}
#define glXGetCurrentDisplay() ((Display *)1)
#define glXIsDirect(d, ctx) True
#define glXQueryExtensionsString(d, screen) "GLX_OML_sync_control"
#define glXGetProcAddress(name) waitForSwap
static GLXDrawable target = 7;
static int released, copies;
static GLenum buffer;
static XEvent queued[3];
static int queuedCount;
#define XEventsQueued(d, mode) queuedCount
#define XCheckIfEvent(d, out, predicate, data) do { \
    for (int i = 0; i < queuedCount; i++) \
        assert(!predicate(d, &queued[i], data)); \
} while (0)
#define glXGetCurrentDrawable() target
#define glXGetCurrentContext() ((GLXContext)1)
#define glXMakeCurrent(d, drawable, ctx) (target = (drawable), True)
#define glDrawBuffer(b) (buffer = (b))
#define glFlush() ((void)0)
#define glXWaitGL() ((void)0)
#define glXDestroyPixmap(d, pixmap) (released++)
#define XFreePixmap(d, pixmap) (released++)
#define XFreeGC(d, gc) (released++)
#define XCopyArea(d, src, dst, gc, sx, sy, w, h, dx, dy) do { \
    assert((counters[2] & 1) && buffer == GL_FRONT); \
    assert((src) == target + 10 && (dst) == 7); \
    assert((sx) == 0 && (sy) == 1024 - (h) && !(dx) && !(dy)); \
    assert((w) == 900 + copies && (h) == 700 - copies); \
    copies++; \
} while (0)

static Uint32 buttons;
#define SDL_GetMouseState(x, y) (*(x) = 300, *(y) = 100, buttons)
#define SDL_GetMouseFocus() 1
#include <X11/extensions/XInput2.h>
static int queries;
static XIDeviceInfo replacement;
#define XIQueryDevice(d, id, n) (queries++, *(n) = 1, &replacement)
#define XIFreeDeviceInfo(info) ((void)0)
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
#ifdef GLX_MESA_query_renderer
static unsigned int accelerated;
static Bool renderer(Display *d, int screen, int index, int attribute, unsigned int *value) {
    assert(d == x11Display(NULL) && screen == 0 && index == 0);
    assert(attribute == GLX_RENDERER_ACCELERATED_MESA);
    *value = accelerated;
    return True;
}
#define glXQueryExtensionsString(d, screen) "GLX_MESA_query_renderer"
#define glXGetProcAddress(name) renderer
#endif
#include "../window_corners.h"

static void testCorners(void) {
#ifdef GLX_MESA_query_renderer
    assert(!alphaSupported(NULL));
    assert(!alphaSupported(x11Display(NULL)));
    accelerated = 1;
    assert(alphaSupported(x11Display(NULL)));
#endif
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

static void requestResize(QuackX11 *s, Uint64 serial, bool extended) {
    Uint64 previous = counters[2];
    XEvent x = {0};
    x.xclient = (XClientMessageEvent){.type = ClientMessage, .window = s->window,
        .message_type = s->protocols, .format = 32,
        .data.l = {s->syncRequest, 0, (Sint32)serial, serial >> 32, extended}};
    assert(hookX11(s, &x));
    assert(counters[2] == previous);
    x.xconfigure = (XConfigureEvent){.type = ConfigureNotify, .window = s->window};
    assert(hookX11(s, &x));
    Input input = pollInput(1, NULL, NULL, NULL);
    assert(input.kind == QUACK_WINDOW && input.button == SDL_EVENT_WINDOW_EXPOSED);
}

static void testProjectFrame(void) {
    QuackX11 s = {.window = 7, .counter = 1, .extended = 2, .protocols = 3, .syncRequest = 4};
    beginProjectX11(&s);
    assert(counters[2] == 1);
    swapX11(&s, NULL);
    assert(counters[2] == 2 && counters[1] == 0);
    assert(swappedAt == 1 && testInterval == 1);

    // Ordinary redraws keep their swap interval and never wait for GLX.
    int before = waits;
    swapX11(&s, NULL);
    assert(swappedAt == 1 && waits == before);

    requestResize(&s, 0xffffffffu, false);
    assert(!counters[1] && counters[2] == 2);
    swapX11(&s, NULL);
    assert(counters[1] == 0xffffffffu && counters[2] == 2);
    assert(swappedAt == 0 && testInterval == 1);

    // An extended request can arrive during project restore. The counter
    // stays odd through the swap and releases the frame across a carry.
    beginProjectX11(&s);
    requestResize(&s, 0xffffffffu, true);
    assert(counters[2] == 0xffffffffu);
    swapX11(&s, NULL);
    assert(counters[2] == 0x100000000ULL);

    // A normal drag sends an even serial. Finish the urgent frame one
    // step after the odd value, past the requested serial.
    requestResize(&s, 0x100000000ULL + 240, true);
    assert(counters[2] == 0x100000000ULL + 243);
    swapX11(&s, NULL);
    assert(counters[2] == 0x100000000ULL + 244);
    assert(swappedAt == 0 && testInterval == 1);
#ifdef GLX_OML_sync_control
    assert(waits == 4);
#endif
}

static void testResizePixmaps(void) {
    QuackX11 s = {.window = 7, .counter = 1, .extended = 2, .protocols = 3, .syncRequest = 4,
        .resize = {.window = 7, .drawable = {8, 9}, .pixels = {18, 19},
                   .gc = (GC)1, .capacityW = 1024, .capacityH = 1024}};
    int before = waits;
    for (int i = 0; i < 4; i++) {
        Uint64 serial = counters[2] + 240;
        requestResize(&s, serial, true);
        resizeFrameX11(&s, 900 + i, 700 - i);
        assert(target == 9 - i%2);
        swapX11(&s, NULL);
        assert(counters[2] == serial + 4 && copies == i + 1 && waits == before);
    }
    // A rapid expansion overtakes a narrow frame. Don't copy it or
    // release the counter until the latest geometry has been rendered.
    Uint64 serial = counters[2] + 240;
    requestResize(&s, serial, true);
    resizeFrameX11(&s, 710, 696);
    queued[0].xconfigure = (XConfigureEvent){.type = ConfigureNotify, .window = 7,
                                              .width = 904, .height = 696};
    queuedCount = 1;
    swapX11(&s, NULL);
    assert(copies == 4 && s.ack == 2 && counters[2] == serial + 3);
    resizeFrameX11(&s, 904, 696);
    queued[1] = queued[0];
    queued[0].xconfigure.height = 550;
    swapX11(&s, NULL);
    assert(copies == 4 && s.ack == 2 && counters[2] == serial + 3);
    // Reversing direction can return to the size we just rendered.
    // Ignore later events for another window.
    queued[2].xconfigure = (XConfigureEvent){.type = ConfigureNotify, .window = 8, .width = 810};
    queuedCount = 3;
    swapX11(&s, NULL);
    assert(copies == 5 && !s.ack && counters[2] == serial + 4);
    queuedCount = 0;
    endResizeX11(&s);
    endResizeX11(&s);
    assert(target == 7 && buffer == GL_BACK && released == 5 && !s.resize.window);
}

static void testSDLInput(void) {
    SDL_Event e = {.wheel = {
        .type = SDL_EVENT_MOUSE_WHEEL, .timestamp = SDL_MS_TO_NS(1234), .which = 42,
        .x = -0.125f, .y = 0.03125f, .direction = SDL_MOUSEWHEEL_FLIPPED,
        .mouse_x = 18, .mouse_y = 32,
    }};
    assert(SDL_PushEvent(&e));
    Input input = pollInput(1, NULL, NULL, NULL);
    assert(input.kind == SDL_EVENT_MOUSE_WHEEL && input.wheelTime == 1234);
    assert(input.wheelDevice == 42 && !input.continuous);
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
        assert(e.wheelDevice == (QUACK_XI_SCROLL | 10));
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
            motion.sourceid = 11; // simultaneous click from a different mouse
            assert(hookX11(&s, x));
            motion.sourceid = 10;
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
    // A switch between already connected pointers must not reset counters.
    XIDeviceChangedEvent change = {.reason = XISlaveSwitch};
    x->xcookie.evtype = XI_DeviceChanged;
    x->xcookie.data = &change;
    assert(hookX11(&s, x) && queries == 0);
    replacement = device;
    change.reason = XIDeviceChange;
    assert(hookX11(&s, x) && queries == 1 && s.axes == 0);
    XIHierarchyEvent hierarchy = {0};
    x->xcookie.evtype = XI_HierarchyChanged;
    x->xcookie.data = &hierarchy;
    assert(hookX11(&s, x) && queries == 2);
    replacement.deviceid = motion.deviceid = motion.sourceid = 11;
    x->xcookie.evtype = XI_Motion;
    x->xcookie.data = &motion;
    value = -20;
    assert(!hookX11(&s, x));
    e = pollInput(1, NULL, NULL, NULL);
    assert(e.wheelDevice == (QUACK_XI_SCROLL | 11) && e.scrollY == -0.125f);
    motion.flags = XIPointerEmulated;
    value = -27;
    assert(hookX11(&s, x));
    assert(!SDL_HasEvent(SDL_EVENT_MOUSE_WHEEL));
}

int main(void) {
    assert(SDL_Init(SDL_INIT_EVENTS));
    testCorners();
    testProjectFrame();
    testResizePixmaps();
    testSDLInput();
    testScroll();
    SDL_Quit();
    return 0;
}
