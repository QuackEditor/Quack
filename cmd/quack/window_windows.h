// WGL resizes the visible drawable immediately. Paint the destination into
// a temporary color buffer while the window still shows its previous frame.
typedef struct {
    SDL_Rect bounds;
    GLuint framebuffer, color;
} WindowsFrame;

#ifdef _WIN32
#include <commctrl.h>
#include <dwmapi.h>

static void discardWindowsFrame(WindowsFrame *frame) {
    glBindFramebuffer(GL_FRAMEBUFFER, 0);
    glDeleteFramebuffers(1, &frame->framebuffer);
    glDeleteRenderbuffers(1, &frame->color);
    *frame = (WindowsFrame){0};
}

static bool stageWindowsFrame(WindowsFrame *frame, SDL_Rect b) {
    frame->bounds = b;
    glGenFramebuffers(1, &frame->framebuffer);
    glBindFramebuffer(GL_FRAMEBUFFER, frame->framebuffer);
    glGenRenderbuffers(1, &frame->color);
    glBindRenderbuffer(GL_RENDERBUFFER, frame->color);
    glRenderbufferStorage(GL_RENDERBUFFER, GL_RGBA8, b.w, b.h);
    glFramebufferRenderbuffer(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_RENDERBUFFER, frame->color);
    glBindRenderbuffer(GL_RENDERBUFFER, 0);
    if (frame->framebuffer && glCheckFramebufferStatus(GL_FRAMEBUFFER) == GL_FRAMEBUFFER_COMPLETE) return true;
    discardWindowsFrame(frame);
    return false;
}

// Fold the move into SDL's synchronous SetWindowPos. SDL then treats any
// WM_DPICHANGED as part of this resize and won't scale the frame again.
static LRESULT CALLBACK projectPosition(HWND hwnd, UINT msg, WPARAM w, LPARAM l,
                                        UINT_PTR id, DWORD_PTR data) {
    if (msg == WM_WINDOWPOSCHANGING) {
        WINDOWPOS *pos = (WINDOWPOS *)l;
        const SDL_Rect *b = (const SDL_Rect *)data;
        pos->flags = (pos->flags & ~(SWP_NOMOVE | SWP_NOSIZE)) | SWP_NOCOPYBITS;
        pos->x = b->x;
        pos->y = b->y;
        pos->cx = b->w;
        pos->cy = b->h;
    }
    return DefSubclassProc(hwnd, msg, w, l);
}

static void restoreWindowsFrame(SDL_Window *win, SDL_Rect b) {
    HWND hwnd = SDL_GetPointerProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_WIN32_HWND_POINTER, NULL);
    bool fullscreen = (SDL_GetWindowFlags(win) & SDL_WINDOW_FULLSCREEN) != 0;
    if (!hwnd || !SetWindowSubclass(hwnd, projectPosition, 0, (DWORD_PTR)&b)) {
        if (fullscreen) SDL_SetWindowFullscreen(win, false);
        SDL_RestoreWindow(win);
        SDL_SetWindowPosition(win, b.x, b.y);
        SDL_SetWindowSize(win, b.w, b.h);
        return;
    }
    if (fullscreen) SDL_SetWindowFullscreen(win, false);
    if (IsZoomed(hwnd)) {
        BOOL disabled = TRUE, previous = FALSE;
        DwmGetWindowAttribute(hwnd, DWMWA_TRANSITIONS_FORCEDISABLED, &previous, sizeof(previous));
        DwmSetWindowAttribute(hwnd, DWMWA_TRANSITIONS_FORCEDISABLED, &disabled, sizeof(disabled));
        SDL_RestoreWindow(win);
        DwmSetWindowAttribute(hwnd, DWMWA_TRANSITIONS_FORCEDISABLED, &previous, sizeof(previous));
    } else if (!fullscreen) {
        SDL_SetWindowSize(win, b.w, b.h);
    }
    RemoveWindowSubclass(hwnd, projectPosition, 0);
}

static void finishWindowsFrame(SDL_Window *win, WindowsFrame *frame) {
    const SDL_Rect b = frame->bounds;
    // Let the GPU finish the first editor or welcome frame at the old
    // window position. Only the final copy needs the resized drawable.
    glFinish();
    // Pace the resize itself to a desktop refresh, so the blit can reach
    // the compositor without queuing a second refresh after SetWindowPos.
    int interval;
    bool paced = SDL_GL_GetSwapInterval(&interval) && interval &&
                 SUCCEEDED(DwmFlush()) && SDL_GL_SetSwapInterval(0);
    restoreWindowsFrame(win, b);
    SDL_PumpEvents();
    int w, h;
    SDL_GetWindowSizeInPixels(win, &w, &h);
    glBindFramebuffer(GL_DRAW_FRAMEBUFFER, 0);
    glViewport(0, 0, w, h);
    glBlitFramebuffer(0, 0, b.w, b.h, 0, 0, w, h, GL_COLOR_BUFFER_BIT, GL_NEAREST);
    SDL_GL_SwapWindow(win);
    if (paced) SDL_GL_SetSwapInterval(interval);
    discardWindowsFrame(frame);
}
#else
static bool stageWindowsFrame(WindowsFrame *frame, SDL_Rect b) { return false; }
static void restoreWindowsFrame(SDL_Window *win, SDL_Rect b) {}
static void finishWindowsFrame(SDL_Window *win, WindowsFrame *frame) {}
#endif
