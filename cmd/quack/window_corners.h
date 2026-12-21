// Only X11 needs a new shape when the window changes size. The native
// compositors on macOS and Windows track the window bounds themselves.
typedef struct { int width, height, radius, mask; } Corners;

#ifdef _WIN32
void setNativeCorners(SDL_Window *win, int radius);
static void updateCorners(SDL_Window *win, Corners *c, int radius, _Bool alpha) {
    if (radius == c->radius) return;
    c->radius = radius;
    setNativeCorners(win, radius);
}
#else
#if defined(SDL_VIDEO_DRIVER_X11)
#include <SDL_syswm.h>
#include <X11/Xatom.h>
#include <X11/extensions/shape.h>

static int compositedX11(Display *d) {
    char name[64];
    SDL_snprintf(name, sizeof(name), "_NET_WM_CM_S%d", DefaultScreen(d));
    Atom cm = XInternAtom(d, name, True);
    return cm != None && XGetSelectionOwner(d, cm) != None;
}
#endif

static void updateCorners(SDL_Window *win, Corners *c, int radius, _Bool alpha) {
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
    // Mutter can reuse a previous ShapeBounding mask during a later swap,
    // clipping a maximized frame to the old floating window. On composited
    // X11 draw the corners in GL and shape only the pointer hit area.
    if (alpha) {
        // Let the compositor skip everything behind the opaque interior.
        unsigned long rects[] = {radius, 0, w-2*radius, h, 0, radius, w, h-2*radius};
        Atom opaque = XInternAtom(display, "_NET_WM_OPAQUE_REGION", False);
        XChangeProperty(display, window, opaque, XA_CARDINAL, 32, PropModeReplace,
                        (unsigned char *)rects, radius ? 8 : 4);
    } else if (compositedX11(display)) {
        // No usable alpha visual. Keep this window rectangular.
        radius = 0;
    }
    int kind = alpha ? ShapeInput : ShapeBounding;
    int event, error;
    if (!XShapeQueryExtension(display, &event, &error)) return;
    if (!radius) {
        XShapeCombineMask(display, window, kind, 0, 0, None, ShapeSet);
        return;
    }

    // Mirror the top arc and send the entire region in one X request.
    XRectangle rows[2*radius+1];
    for (int y = 0; y < radius; y++) {
        double dy = radius - y - 0.5;
        int x = radius - (int)(SDL_sqrt(radius*radius - dy*dy) + 0.5);
        rows[y] = (XRectangle){x, y, w-2*x, 1};
        rows[2*radius-y] = (XRectangle){x, h-1-y, w-2*x, 1};
    }
    rows[radius] = (XRectangle){0, radius, w, h-2*radius};
    XShapeCombineRectangles(display, window, kind, 0, 0,
                            rows, 2*radius+1, ShapeSet, YXBanded);
#endif
}
#endif

#if defined(SDL_VIDEO_DRIVER_X11) && defined(SDL_VIDEO_OPENGL_GLX) && defined(SDL_HINT_VIDEO_X11_WINDOW_VISUALID) && SDL_VERSION_ATLEAST(2,24,0)
#include <GL/glx.h>
#define QUACK_X11_ALPHA

// An 8-bit GL alpha channel alone can still produce a 24-bit X window.
// Choose a double-buffered ARGB visual so the compositor sees our alpha.
static VisualID alphaVisual(Display *d) {
    if (!compositedX11(d)) return 0;
    int screen = DefaultScreen(d);
#ifdef GLX_MESA_query_renderer
    // Mesa's software GLX path can upload a 24-bit SHM image to the
    // forced 32-bit visual, which the X server rejects at swap time.
    const char *extensions = glXQueryExtensionsString(d, screen);
    if (extensions && SDL_strstr(extensions, "GLX_MESA_query_renderer")) {
        PFNGLXQUERYRENDERERINTEGERMESAPROC query = (PFNGLXQUERYRENDERERINTEGERMESAPROC)
            glXGetProcAddress((const GLubyte *)"glXQueryRendererIntegerMESA");
        unsigned int accelerated;
        if (query && query(d, screen, 0, GLX_RENDERER_ACCELERATED_MESA, &accelerated) && !accelerated) return 0;
    }
#endif
    const int attrs[] = {GLX_DRAWABLE_TYPE, GLX_WINDOW_BIT, GLX_DOUBLEBUFFER, True,
                         GLX_X_VISUAL_TYPE, GLX_TRUE_COLOR, GLX_ALPHA_SIZE, 8, None};
    int count = 0;
    GLXFBConfig *configs = glXChooseFBConfig(d, screen, attrs, &count);
    VisualID id = 0;
    for (int i = 0; configs && i < count && !id; i++) {
        XVisualInfo *v = glXGetVisualFromFBConfig(d, configs[i]);
        if (v && v->depth == 32) id = v->visualid;
        XFree(v);
    }
    XFree(configs);
    return id;
}
#endif

static SDL_Window *alphaWindow(const char *title, SDL_Rect b, Uint32 flags, SDL_GLContext *ctx, _Bool x11) {
    int compat = 0;
    if (x11) {
#ifdef QUACK_X11_ALPHA
        if (SDL_GetHint(SDL_HINT_VIDEO_X11_WINDOW_VISUALID)) return NULL;
        Display *d = XOpenDisplay(NULL);
        if (!d) return NULL;
        VisualID id = alphaVisual(d);
        XCloseDisplay(d);
        if (!id) return NULL;
        char value[32];
        SDL_snprintf(value, sizeof(value), "%lu", id);
        if (!SDL_SetHint(SDL_HINT_VIDEO_X11_WINDOW_VISUALID, value)) return NULL;
#else
        return NULL;
#endif
    } else {
#if defined(SDL_VIDEO_DRIVER_WAYLAND) && defined(SDL_HINT_VIDEO_EGL_ALLOW_TRANSPARENCY)
        // sdl2-compat maps SDL_CreateShapedWindow to a transparent SDL3 window.
        SDL_version v;
        SDL_GetVersion(&v);
        compat = v.minor == 32 && v.patch >= 50;
        if (!compat && !SDL_SetHint(SDL_HINT_VIDEO_EGL_ALLOW_TRANSPARENCY, "1")) return NULL;
#else
        return NULL;
#endif
    }
    SDL_GL_SetAttribute(SDL_GL_ALPHA_SIZE, 8);
    SDL_Window *win = compat ? SDL_CreateShapedWindow(title, b.x, b.y, b.w, b.h, flags)
                             : SDL_CreateWindow(title, b.x, b.y, b.w, b.h, flags);
#ifdef QUACK_X11_ALPHA
    if (x11) SDL_ResetHint(SDL_HINT_VIDEO_X11_WINDOW_VISUALID);
#endif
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
#ifdef SDL_HINT_VIDEO_EGL_ALLOW_TRANSPARENCY
    if (!x11 && !compat) SDL_ResetHint(SDL_HINT_VIDEO_EGL_ALLOW_TRANSPARENCY);
#endif
    return NULL;
}
