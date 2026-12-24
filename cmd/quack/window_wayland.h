// Wayland needs the serial of the original press to start a compositor
// move. SDL keeps it internally, so observe it on the same seat.
#ifdef __linux__
#include <wayland-client.h>
#include <linux/input-event-codes.h>

typedef struct {
    SDL_Window *win;
    Frame *frame;
    struct wl_registry *registry;
    struct wl_seat *seat;
    struct wl_pointer *pointer;
    uint32_t serial, pressed;
    int moving;
} QuackWayland;

static int observePointer(const void *data, void *target, uint32_t opcode,
                          const struct wl_message *msg, union wl_argument *args) {
    QuackWayland *w = (QuackWayland *)data;
    if (target == w->registry && !w->seat && !strcmp(msg->name, "global") &&
        !strcmp(args[1].s, "wl_seat") && args[2].u >= 5) {
        w->seat = wl_registry_bind(w->registry, args[0].u, &wl_seat_interface, 5);
        wl_proxy_add_dispatcher((struct wl_proxy *)w->seat, observePointer, w, NULL);
    } else if (target == w->seat && !w->pointer && !strcmp(msg->name, "capabilities") &&
               (args[0].u & WL_SEAT_CAPABILITY_POINTER)) {
        w->pointer = wl_seat_get_pointer(w->seat);
        wl_proxy_add_dispatcher((struct wl_proxy *)w->pointer, observePointer, w, NULL);
    } else if (target == w->pointer && !strcmp(msg->name, "button") && args[2].u == BTN_LEFT) {
        w->serial = args[3].u == WL_POINTER_BUTTON_STATE_PRESSED ? args[0].u : 0;
        // Keep double clicks when the first press moved by a pixel or two.
        int clicks = 1;
        if (w->serial) {
            if (w->moving && args[1].u - w->pressed < 500) clicks = 2;
            w->pressed = args[1].u;
        }
        // A compositor move can consume the release. SDL then still has
        // the button down and drops the next press as a duplicate.
        if (w->moving && w->serial && SDL_GetMouseFocus() == w->win) {
            float x, y;
            SDL_MouseButtonFlags buttons = SDL_GetMouseState(&x, &y);
            SDL_Point p = {x, y};
            if ((buttons & SDL_BUTTON_LMASK) &&
                (!w->frame || frameHit(w->win, &p, w->frame) == SDL_HITTEST_NORMAL) &&
                !SDL_HasEvent(SDL_EVENT_MOUSE_BUTTON_DOWN)) {
                SDL_Event e = {.button = {.type = SDL_EVENT_MOUSE_BUTTON_DOWN, .windowID = SDL_GetWindowID(w->win),
                    .x = p.x, .y = p.y, .down = true, .button = SDL_BUTTON_LEFT, .clicks = clicks}};
                SDL_PushEvent(&e);
            }
        }
        w->moving = 0;
    }
    return 0;
}

static QuackWayland *observeWayland(SDL_Window *win, Frame *frame) {
    struct wl_display *display = SDL_GetPointerProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_WAYLAND_DISPLAY_POINTER, NULL);
    if (!display) return NULL;
    QuackWayland *w = calloc(1, sizeof(*w));
    if (!w) return NULL;
    w->win = win;
    w->frame = frame;
    w->registry = wl_display_get_registry(display);
    wl_proxy_add_dispatcher((struct wl_proxy *)w->registry, observePointer, w, NULL);
    return w;
}

static void moveWayland(SDL_Window *win, QuackWayland *w) {
    if (!w->serial) return;
    struct wl_proxy *toplevel = SDL_GetPointerProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_WAYLAND_XDG_TOPLEVEL_POINTER, NULL);
    if (!toplevel) return;
    enum { XDG_TOPLEVEL_MOVE = 5 };
    wl_proxy_marshal(toplevel, XDG_TOPLEVEL_MOVE, w->seat, w->serial);
    w->serial = 0;
    w->moving = 1;
}

static void removeWayland(QuackWayland *w) {
    if (!w) return;
    if (w->pointer) wl_pointer_release(w->pointer);
    if (w->seat) wl_seat_release(w->seat);
    wl_registry_destroy(w->registry);
    free(w);
}
#else
typedef struct QuackWayland QuackWayland;
static QuackWayland *observeWayland(SDL_Window *win, Frame *frame) { return NULL; }
static void moveWayland(SDL_Window *win, QuackWayland *w) {}
static void removeWayland(QuackWayland *w) {}
#endif

static const char *waylandExport(SDL_Window *win) {
    return SDL_GetStringProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_WAYLAND_XDG_TOPLEVEL_EXPORT_HANDLE_STRING, NULL);
}
