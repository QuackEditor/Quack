// Only X11 needs a new shape when the window changes size. The native
// compositors on macOS and Windows track the window bounds themselves.
typedef struct { int width, height, radius, mask; } Corners;

#if defined(__APPLE__) || defined(_WIN32)
void setNativeCorners(SDL_Window *win, int radius);
static void updateCorners(SDL_Window *win, Corners *c, int radius) {
    if (radius == c->radius) return;
    c->radius = radius;
    setNativeCorners(win, radius);
}
#else
#if defined(SDL_VIDEO_DRIVER_X11)
#include <SDL_syswm.h>
#include <X11/extensions/shape.h>
#endif

static void updateCorners(SDL_Window *win, Corners *c, int radius) {
    int w, h;
    SDL_GetWindowSize(win, &w, &h);
    if (c->width == w && c->height == h && c->radius == radius) return;
    *c = (Corners){w, h, radius, 0};

    // A window manager can enter fullscreen without changing SDL's flags.
    SDL_Rect screen;
    if (w <= 2*radius || h <= 2*radius ||
        (SDL_GetDisplayBounds(SDL_GetWindowDisplayIndex(win), &screen) == 0 &&
         w == screen.w && h == screen.h)) radius = 0;
    c->mask = radius != 0;

#if defined(SDL_VIDEO_DRIVER_X11)
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (!SDL_GetWindowWMInfo(win, &info) || info.subsystem != SDL_SYSWM_X11) return;
    Display *display = info.info.x11.display;
    Window window = info.info.x11.window;
    int event, error;
    if (!XShapeQueryExtension(display, &event, &error)) return;
    if (!radius) {
        XShapeCombineMask(display, window, ShapeBounding, 0, 0, None, ShapeSet);
        return;
    }

    // Clip both rendering and hit testing, even without a compositor.
    // Mirror the top arc and send the entire region in one X request.
    XRectangle rows[2*radius+1];
    for (int y = 0; y < radius; y++) {
        double dy = radius - y - 0.5;
        int x = radius - (int)(SDL_sqrt(radius*radius - dy*dy) + 0.5);
        rows[y] = (XRectangle){x, y, w-2*x, 1};
        rows[2*radius-y] = (XRectangle){x, h-1-y, w-2*x, 1};
    }
    rows[radius] = (XRectangle){0, radius, w, h-2*radius};
    XShapeCombineRectangles(display, window, ShapeBounding, 0, 0,
                            rows, 2*radius+1, ShapeSet, YXBanded);
#endif
}
#endif

// Wayland has no window shape API. Ask for an alpha surface and let the
// editor mask the four corners at drawable resolution. sdl2-compat maps
// SDL_CreateShapedWindow to a hidden, transparent SDL3 window.
static SDL_Window *alphaWindow(const char *title, SDL_Rect b, Uint32 flags, SDL_GLContext *ctx) {
#if defined(SDL_VIDEO_DRIVER_WAYLAND) && defined(SDL_HINT_VIDEO_EGL_ALLOW_TRANSPARENCY)
    SDL_version v;
    SDL_GetVersion(&v);
    int compat = v.minor == 32 && v.patch >= 50;
    if (!compat && !SDL_SetHint(SDL_HINT_VIDEO_EGL_ALLOW_TRANSPARENCY, "1")) return NULL;
    SDL_GL_SetAttribute(SDL_GL_ALPHA_SIZE, 8);
    SDL_Window *win = compat ? SDL_CreateShapedWindow(title, b.x, b.y, b.w, b.h, flags)
                             : SDL_CreateWindow(title, b.x, b.y, b.w, b.h, flags);
    if (win) {
        int bits;
        *ctx = SDL_GL_CreateContext(win);
        if (*ctx && SDL_GL_GetAttribute(SDL_GL_ALPHA_SIZE, &bits) == 0 && bits >= 8) return win;
        if (*ctx) SDL_GL_DeleteContext(*ctx);
        SDL_DestroyWindow(win);
        *ctx = NULL;
    }
    // Let the caller retry with the usual opaque framebuffer.
    SDL_GL_SetAttribute(SDL_GL_ALPHA_SIZE, 0);
    if (!compat) SDL_ResetHint(SDL_HINT_VIDEO_EGL_ALLOW_TRANSPARENCY);
#endif
    return NULL;
}
