// Replay Direct Manipulation callbacks without requiring a physical touchpad.
#include "../touchpad_windows.c"
#include <assert.h>

static float x, y;
static HRESULT WINAPI transform(IDirectManipulationContent *content, float *m, DWORD count) {
    assert(count == 6);
    m[0] = m[3] = 1;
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
    return S_OK;
}
static HRESULT WINAPI update(IDirectManipulationUpdateManager *manager, IDirectManipulationFrameInfoProvider *provider) {
    return S_OK;
}

int main(void) {
    SDL_SetMainReady();
    assert(SDL_Init(SDL_INIT_EVENTS) == 0);
    IDirectManipulationViewportVtbl viewVT = {.GetViewportRect = bounds, .ZoomToRect = reset};
    IDirectManipulationContentVtbl contentVT = {.GetContentTransform = transform};
    IDirectManipulationUpdateManagerVtbl updateVT = {.Update = update};
    Viewport view = {&viewVT};
    IDirectManipulationContent content = {&contentVT};
    IDirectManipulationUpdateManager updates = {&updateVT};
    QETouchpad p = {.events = {&eventsVT}, .interaction = {&interactionVT}, .refs = 1,
                    .updates = &updates, .hwnd = GetDesktopWindow()};
    Interaction *i;
    assert(query(&p.events, &IID_IDirectManipulationInteractionEventHandler, (void **)&i) == S_OK);
    int timeout = 500, mx, my;
    float dx, dy;
    for (int gesture = 0; gesture < 2; gesture++) {
        assert(!readTouchpad(&p, &timeout, &mx, &my, &dx, &dy) && timeout == 500);
        interaction(i, NULL, DIRECTMANIPULATION_INTERACTION_BEGIN);
        status(&p.events, &view, DIRECTMANIPULATION_RUNNING, DIRECTMANIPULATION_READY);
        // The transform is cumulative. Several callbacks can arrive per frame.
        for (int n = 1; n <= 4; n++) {
            y = -0.25f * n;
            contentUpdated(&p.events, &view, &content);
        }
        assert(readTouchpad(&p, &timeout, &mx, &my, &dx, &dy));
        assert(dx == 0 && dy == -1 && timeout < 500);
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
    }
    assert(interactionRelease(i) == 1);
    SDL_Quit();
    return 0;
}
