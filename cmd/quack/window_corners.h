// Only X11 needs a new shape when the window changes size. The native
// compositors on macOS and Windows track the window bounds themselves.
typedef struct { int width, height, radius, mask, bounding; } Corners;

#ifdef _WIN32
void setNativeCorners(SDL_Window *win, int radius);
static void updateCorners(SDL_Window *win, Corners *c, int radius, _Bool alpha) {
    if (radius == c->radius) return;
    c->radius = radius;
    setNativeCorners(win, radius);
}
#else
#ifdef QUACK_X11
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
    *c = (Corners){.width = w, .height = h, .radius = radius};

    // A window manager can enter fullscreen without changing SDL's flags.
    SDL_Rect screen;
    if (w <= 2*radius || h <= 2*radius ||
        (SDL_GetDisplayBounds(SDL_GetDisplayForWindow(win), &screen) &&
         w == screen.w && h == screen.h)) radius = 0;
    c->mask = radius != 0;

#ifdef QUACK_X11
    Display *display = x11Display(win);
    if (!display) return;
    Window window = x11WindowID(win);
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
    c->bounding = kind == ShapeBounding;
#endif
}
#endif

// On bare X11 the old rounded outline clips the visible window as it grows.
// Drop it before the move and let updateCorners rebuild it at the actual size.
static void prepareCornerResize(SDL_Window *win, Corners *c, int w, int h) {
#ifdef QUACK_X11
    if (!c->bounding || (w <= c->width && h <= c->height)) return;
    XShapeCombineMask(x11Display(win), x11WindowID(win), ShapeBounding, 0, 0, None, ShapeSet);
    *c = (Corners){0};
#endif
}

static SDL_Window *createDesktopWindow(const char *title, SDL_Rect b, SDL_WindowFlags flags) {
    SDL_PropertiesID props = SDL_CreateProperties();
    if (!props) return NULL;
    SDL_SetStringProperty(props, SDL_PROP_WINDOW_CREATE_TITLE_STRING, title);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_X_NUMBER, b.x);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_Y_NUMBER, b.y);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_WIDTH_NUMBER, b.w);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_HEIGHT_NUMBER, b.h);
    SDL_SetNumberProperty(props, SDL_PROP_WINDOW_CREATE_FLAGS_NUMBER, flags);
    SDL_Window *win = SDL_CreateWindowWithProperties(props);
    SDL_DestroyProperties(props);
    return win;
}

#ifdef QUACK_X11
#include <GL/glx.h>
static bool alphaSupported(Display *d) {
    if (!d) return false;
#ifdef GLX_MESA_query_renderer
    int screen = DefaultScreen(d);
    // Mesa's software GLX path can upload a 24-bit SHM image to the
    // forced 32-bit visual, which the X server rejects at swap time.
    const char *extensions = glXQueryExtensionsString(d, screen);
    if (extensions && SDL_strstr(extensions, "GLX_MESA_query_renderer")) {
        PFNGLXQUERYRENDERERINTEGERMESAPROC query = (PFNGLXQUERYRENDERERINTEGERMESAPROC)
            glXGetProcAddress((const GLubyte *)"glXQueryRendererIntegerMESA");
        unsigned int accelerated;
        if (query && query(d, screen, 0, GLX_RENDERER_ACCELERATED_MESA, &accelerated) && !accelerated) return false;
    }
#endif
    return true;
}
#endif

static SDL_Window *alphaWindow(const char *title, SDL_Rect b, SDL_WindowFlags flags, SDL_GLContext *ctx, bool x11) {
#ifdef QUACK_X11
    if (x11) {
        Display *d = XOpenDisplay(NULL);
        if (!d) return NULL;
        bool supported = compositedX11(d);
        XCloseDisplay(d);
        if (!supported) return NULL;
    }
#endif
    // SDL selects the composited visual and EGL config for the active driver.
    SDL_GL_SetAttribute(SDL_GL_ALPHA_SIZE, 8);
    SDL_Window *win = createDesktopWindow(title, b, flags | SDL_WINDOW_TRANSPARENT);
#ifdef QUACK_X11
    // SDL has initialized GLX on this connection. Probing on a throwaway
    // display loads a second driver instance. Reject software GLX before
    // creating a context or swapping any buffers on the alpha visual.
    if (win && x11 && !alphaSupported(x11Display(win))) {
        SDL_DestroyWindow(win);
        win = NULL;
    }
#endif
    if (win) {
        int bits;
        *ctx = SDL_GL_CreateContext(win);
        if (*ctx && SDL_GL_GetAttribute(SDL_GL_ALPHA_SIZE, &bits) && bits >= 8) return win;
        if (*ctx) SDL_GL_DestroyContext(*ctx);
        SDL_DestroyWindow(win);
        *ctx = NULL;
    }
    SDL_GL_SetAttribute(SDL_GL_ALPHA_SIZE, 0);
    return NULL;
}
