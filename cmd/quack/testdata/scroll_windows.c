// Exercise the real SDL window and replay both touchpad input paths.
#include "../touchpad_windows.c"
#include <SDL3/SDL_main.h>
#include <assert.h>
#include <stdio.h>

static float x, y, zoom = 1;
static HRESULT WINAPI transform(IDirectManipulationContent *content, float *m, DWORD count) {
    assert(count == 6);
    m[0] = m[3] = zoom;
    m[4] = x;
    m[5] = y;
    return S_OK;
}
static HRESULT WINAPI bounds(Viewport *view, RECT *r) {
    *r = (RECT){0, 0, 1200, 800};
    return S_OK;
}
static HRESULT WINAPI reset(Viewport *view, float l, float t, float r, float b, BOOL animate) {
    assert(r == 1200 && b == 800 && !animate);
    x = y = 0;
    zoom = 1;
    return S_OK;
}
static HRESULT WINAPI update(IDirectManipulationUpdateManager *manager, IDirectManipulationFrameInfoProvider *provider) {
    return S_OK;
}

static void testViewport(void) {
    IDirectManipulationViewportVtbl viewVT = {.GetViewportRect = bounds, .ZoomToRect = reset};
    IDirectManipulationContentVtbl contentVT = {.GetContentTransform = transform};
    IDirectManipulationUpdateManagerVtbl updateVT = {.Update = update};
    Viewport view = {&viewVT};
    IDirectManipulationContent content = {&contentVT};
    IDirectManipulationUpdateManager updates = {&updateVT};
    QuackTouchpad p = {.events = {&eventsVT}, .interaction = {&interactionVT}, .refs = 1,
                    .updates = &updates, .hwnd = GetDesktopWindow()};
    Interaction *i;
    assert(query(&p.events, &IID_IDirectManipulationInteractionEventHandler, (void **)&i) == S_OK);
    int timeout = 500, mx, my;
    float dx, dy;
    for (int gesture = 0; gesture < 2; gesture++) {
        assert(!readTouchpad(&p, &timeout, &mx, &my, &dx, &dy) && timeout == 500);
        interaction(i, NULL, DIRECTMANIPULATION_INTERACTION_BEGIN);
        y = -0.125f;
        contentUpdated(&p.events, &view, &content);
        assert(readTouchpad(&p, &timeout, &mx, &my, &dx, &dy) && dy == -0.125f);
        status(&p.events, &view, DIRECTMANIPULATION_RUNNING, DIRECTMANIPULATION_READY);
        // The transform is cumulative. Several callbacks can arrive per frame.
        for (int n = 1; n <= 4; n++) {
            y = -0.25f * n;
            contentUpdated(&p.events, &view, &content);
        }
        assert(readTouchpad(&p, &timeout, &mx, &my, &dx, &dy));
        assert(dx == 0 && dy == -0.875f && timeout < 500);
        status(&p.events, &view, DIRECTMANIPULATION_INERTIA, DIRECTMANIPULATION_RUNNING);
        y = -1.5f;
        x = 0.125f;
        contentUpdated(&p.events, &view, &content);
        status(&p.events, &view, DIRECTMANIPULATION_READY, DIRECTMANIPULATION_INERTIA);
        contentUpdated(&p.events, &view, &content);
        interaction(i, NULL, DIRECTMANIPULATION_INTERACTION_END);
        timeout = 500;
        assert(readTouchpad(&p, &timeout, &mx, &my, &dx, &dy));
        assert(dx == 0.125f && dy == -0.5f && x == 0 && y == 0 && timeout == 500);
        zoom = 1.25f;
        y = -100;
        contentUpdated(&p.events, &view, &content);
        status(&p.events, &view, DIRECTMANIPULATION_READY, DIRECTMANIPULATION_RUNNING);
        assert(!p.pinch && !p.dx && !p.dy && y == 0 && zoom == 1);
    }
    assert(interactionRelease(i) == 1);
}

static UINT32 frames;
static int reports;
static BOOL WINAPI history(UINT32 id, UINT32 *count, UINT32 *contacts, POINTER_TOUCH_INFO *touch) {
    if (id != 42) return FALSE;
    *count = frames;
    *contacts = 2;
    if (touch) {
        for (UINT32 i = 0; i < frames * 2; i++) {
            touch[i] = (POINTER_TOUCH_INFO){0};
            touch[i].pointerInfo.pointerType = PT_TOUCHPAD;
            touch[i].pointerInfo.frameId = frames - i/2;
            touch[i].pointerInfo.pointerId = 42 + i%2;
            touch[i].pressure = 100 + i;
        }
    }
    return TRUE;
}

static BOOL WINAPI report(HWND hwnd, BOOL on) {
    assert(on == (reports == 0));
    reports++;
    return TRUE;
}

static HRESULT WINAPI process(HINTERACTIONCONTEXT ctx, UINT32 count, UINT32 contacts, const POINTER_TYPE_INFO *in) {
    assert(count == frames && contacts == 2);
    for (UINT32 i = 0; i < frames * 2; i++) {
        assert(in[i].type == PT_TOUCHPAD && in[i].touchInfo.pressure == 100 + i);
        assert(in[i].touchInfo.pointerInfo.pointerId == 42 + i%2);
        assert(in[i].touchInfo.pointerInfo.frameId == frames - i/2);
    }
    INTERACTION_CONTEXT_OUTPUT out = {.interactionId = INTERACTION_ID_MANIPULATION};
    out.arguments.manipulation.delta.translationY = -0.25f;
    for (UINT32 j = 0; j < frames; j++) pan((void *)ctx, &out);
    return S_OK;
}

static void testFrames(void) {
    QuackTouchpad p = {.hwnd = GetDesktopWindow(), .history = history, .process = process, .reportInertia = report};
    p.context = (HINTERACTIONCONTEXT)&p;
    int timeout = 500, mx, my;
    float dx, dy;
    assert(!readFrames(&p, 41));
    for (frames = 1; frames <= 16; frames *= 2) {
        assert(readFrames(&p, 42));
        assert(readTouchpad(&p, &timeout, &mx, &my, &dx, &dy));
        assert(dx == 0 && dy == -0.25f * frames && timeout == 500);
        assert(!readTouchpad(&p, &timeout, &mx, &my, &dx, &dy));
    }
    INTERACTION_CONTEXT_OUTPUT out = {.interactionId = INTERACTION_ID_MANIPULATION,
                                      .interactionFlags = INTERACTION_FLAG_INERTIA};
    out.arguments.manipulation.delta.translationX = 0.125f;
    pan(&p, &out);
    assert(p.active && reports == 1);
    out.interactionFlags = INTERACTION_FLAG_END | INTERACTION_FLAG_CANCEL;
    pan(&p, &out);
    assert(!p.active && reports == 2);
    assert(readTouchpad(&p, &timeout, &mx, &my, &dx, &dy));
    assert(dx == 0.125f && dy == 0 && timeout == 500);
}

static void testWheel(int tryFrames) {
    SDL_Window *win = SDL_CreateWindow("Quack input", 300, 240, SDL_WINDOW_HIDDEN);
    assert(win);
    QuackTouchpad *pad = createTouchpad(win, tryFrames);
    assert(pad && (tryFrames || pad->view));
    printf("Windows touchpad backend: %s\n", touchpadSource(pad));
    SDL_FlushEvents(SDL_EVENT_FIRST, SDL_EVENT_LAST);
    // Send Win32 messages through the native subclass and the SDL3 event queue.
    int amounts[] = {1, -40, 120, -1};
    for (int i = 0; i < 4; i++) {
        int horizontal = i & 1;
        SendMessageW(pad->hwnd, horizontal ? WM_MOUSEHWHEEL : WM_MOUSEWHEEL,
                     MAKEWPARAM(0, amounts[i]), MAKELPARAM(100, 100));
        SDL_Event e;
        assert(SDL_PeepEvents(&e, 1, SDL_GETEVENT, SDL_EVENT_MOUSE_WHEEL, SDL_EVENT_MOUSE_WHEEL) == 1);
        float delta = (float)amounts[i] / WHEEL_DELTA;
        assert(e.wheel.x == (horizontal ? delta : 0));
        assert(e.wheel.y == (horizontal ? 0 : delta));
        assert(!SDL_HasEvent(SDL_EVENT_MOUSE_WHEEL) && !pad->dx && !pad->dy);
    }
    removeTouchpad(pad);
    SDL_DestroyWindow(win);
}

int main(void) {
    SDL_SetMainReady();
    assert(SDL_Init(SDL_INIT_VIDEO));
    testViewport();
    testFrames();
    testWheel(0); // Always exercise the Windows 10 path on newer runners.
    testWheel(1);
    SDL_Quit();
    return 0;
}
