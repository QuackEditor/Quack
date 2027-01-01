// Collapse SDL's window events into the editor's existing window dispatch.
// Copy borrowed text in Go before the next SDL event pump.
enum { QUACK_WINDOW = SDL_EVENT_WINDOW_FIRST, QUACK_PAN_PIXELS = 2 };
typedef struct {
    int kind, x, y, button, clicks, mod, continuous, repeat;
    SDL_HitTestResult hit;
    Uint32 wheelTime, wheelDevice;
    float scrollX, scrollY;
    const char *text;
    uintptr_t file;
} Input;

static Input pollInput(int timeout, SDL_Window *win, Frame *frame, QuackTouchpad *pad) {
    Input r = {0};
#ifdef _WIN32
    if (pad && readTouchpad(pad, &timeout, &r.x, &r.y, &r.scrollX, &r.scrollY)) {
        r.kind = SDL_EVENT_MOUSE_WHEEL;
        r.wheelTime = SDL_GetTicks();
        r.continuous = QUACK_PAN_PIXELS;
        r.mod = SDL_GetModState();
        return r;
    }
#endif
    SDL_Event e;
    if (!SDL_WaitEventTimeout(&e, timeout)) return r;
    if (e.type == SDL_EVENT_USER + 1) return (Input){.kind = -1};
    // A settings dialog shares the event queue with its parent. In particular
    // the parent's focus loss and button release don't belong to the dialog.
    SDL_Window *source = SDL_GetWindowFromEvent(&e);
    if (source && source != win && e.type != SDL_EVENT_DROP_FILE) return (Input){.kind = -1};
    r.kind = e.type;
    r.mod = SDL_GetModState();
    if (e.type >= SDL_EVENT_WINDOW_FIRST && e.type <= SDL_EVENT_WINDOW_LAST) {
        r.kind = QUACK_WINDOW;
        r.button = e.type;
        return r;
    }
    switch (e.type) {
    case SDL_EVENT_DROP_FILE:
        r.text = e.drop.data;
        break;
    case SDL_EVENT_USER:
        r.file = (uintptr_t)e.user.data1;
        break;
    case SDL_EVENT_KEY_DOWN:
        r.text = SDL_GetKeyName(e.key.key);
        r.mod = e.key.mod;
        r.repeat = e.key.repeat;
        break;
    case SDL_EVENT_KEY_UP:
        r.mod = e.key.mod;
        break;
    case SDL_EVENT_TEXT_INPUT:
        r.text = e.text.text;
        break;
    case SDL_EVENT_MOUSE_BUTTON_DOWN:
    case SDL_EVENT_MOUSE_BUTTON_UP:
        r.x = e.button.x;
        r.y = e.button.y;
        r.button = e.button.button;
        r.clicks = e.button.clicks;
        break;
    case SDL_EVENT_MOUSE_MOTION:
        r.x = e.motion.x;
        r.y = e.motion.y;
        break;
    case SDL_EVENT_MOUSE_WHEEL: {
        // Cocoa already applies Natural Scrolling to both deltas. SDL's
        // FLIPPED flag describes that adjustment, so keep the delivered signs.
        float sign = 1;
#ifndef __APPLE__
        if (e.wheel.direction == SDL_MOUSEWHEEL_FLIPPED) sign = -1;
#endif
        r.wheelTime = SDL_NS_TO_MS(e.wheel.timestamp);
        r.wheelDevice = e.wheel.which;
        r.continuous = (e.wheel.which & 0xffff0000u) == QUACK_XI_SCROLL;
        r.scrollX = sign * e.wheel.x;
        r.scrollY = sign * e.wheel.y;
        r.x = e.wheel.mouse_x;
        r.y = e.wheel.mouse_y;
        break;
    }
    }
    if (frame && (e.type == SDL_EVENT_MOUSE_MOTION || e.type == SDL_EVENT_MOUSE_BUTTON_UP)) {
        SDL_Point p = { r.x, r.y };
        r.hit = frameHit(win, &p, frame);
    }
    return r;
}
