// Replay a trackpad gesture through the native SDL filter without an X server.
#include <SDL.h>
#include <assert.h>

static Uint32 buttons;
#define SDL_GetMouseState(x, y) (*(x) = 300, *(y) = 100, buttons)
#define SDL_GetMouseFocus() 1
#include "../window_x11.h"

int main(void) {
#ifdef SDL_VIDEO_DRIVER_X11
    XIValuatorClassInfo counter = {.type = XIValuatorClass, .number = 3, .mode = XIModeRelative};
    XIScrollClassInfo axis = {.type = XIScrollClass, .number = 3,
                              .scroll_type = XIScrollTypeVertical, .increment = -8};
    XIAnyClassInfo *classes[] = {(XIAnyClassInfo *)&axis, (XIAnyClassInfo *)&counter};
    XIDeviceInfo device = {.deviceid = 10, .classes = classes, .num_classes = 2};
    QEX11 s = {.opcode = 131, .window = 1, .devices = &device, .count = 1};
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
