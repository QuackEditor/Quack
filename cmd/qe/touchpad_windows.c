// Windows normally translates two-finger pans to wheel messages. A Direct
// Manipulation viewport gives us the original translation, including inertia.
// Only claim precision touchpads. SDL still handles wheels, pens and touch.
#ifndef WINVER
#define WINVER 0x0A00
#endif
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0A00
#endif
#define COBJMACROS
#define SDL_MAIN_HANDLED
#include <SDL.h>
#include <SDL_syswm.h>
#include <commctrl.h>
#include <initguid.h>
#include <directmanipulation.h>
#include <stdlib.h>

typedef IDirectManipulationViewportEventHandler Events;
typedef IDirectManipulationInteractionEventHandler Interaction;
typedef IDirectManipulationViewport Viewport;
typedef struct QETouchpad {
    Events events;
    Interaction interaction;
    LONG refs;
    HWND hwnd;
    IDirectManipulationManager *manager;
    IDirectManipulationUpdateManager *updates;
    Viewport *view;
    DWORD cookie;
    int registered, active, moving;
    POINT cursor;
    float x, y, dx, dy;
    Uint32 next;
} QETouchpad;

static ULONG WINAPI retain(Events *self) {
    return InterlockedIncrement(&((QETouchpad *)self)->refs);
}
static ULONG WINAPI release(Events *self) {
    ULONG refs = InterlockedDecrement(&((QETouchpad *)self)->refs);
    if (!refs) free(self);
    return refs;
}
static HRESULT WINAPI query(Events *self, REFIID id, void **out) {
    if (!out) return E_POINTER;
    if (IsEqualIID(id, &IID_IUnknown) || IsEqualIID(id, &IID_IDirectManipulationViewportEventHandler))
        *out = self;
    else if (IsEqualIID(id, &IID_IDirectManipulationInteractionEventHandler))
        *out = &((QETouchpad *)self)->interaction;
    else {
        *out = NULL;
        return E_NOINTERFACE;
    }
    retain(self);
    return S_OK;
}

#define OWNER(i) CONTAINING_RECORD(i, QETouchpad, interaction)
static ULONG WINAPI interactionRetain(Interaction *i) { return retain(&OWNER(i)->events); }
static ULONG WINAPI interactionRelease(Interaction *i) { return release(&OWNER(i)->events); }
static HRESULT WINAPI interactionQuery(Interaction *i, REFIID id, void **out) {
    return query(&OWNER(i)->events, id, out);
}

// Interaction notifications arrive on the window thread even while manual
// updates are asleep. Wake SDL once, then poll only during this gesture.
static HRESULT WINAPI interaction(Interaction *i, IDirectManipulationViewport2 *view,
                                  DIRECTMANIPULATION_INTERACTION_TYPE type) {
    QETouchpad *p = OWNER(i);
    if (!p->hwnd) return S_OK;
    if (type == DIRECTMANIPULATION_INTERACTION_BEGIN) {
        p->active = 1;
        p->next = SDL_GetTicks();
        GetCursorPos(&p->cursor);
        ScreenToClient(p->hwnd, &p->cursor);
        SDL_Event wake = {.type = SDL_USEREVENT};
        SDL_PushEvent(&wake);
    } else if (type == DIRECTMANIPULATION_INTERACTION_END) {
        p->active = 0;
    }
    return S_OK;
}

static HRESULT WINAPI status(Events *self, Viewport *view, DIRECTMANIPULATION_STATUS current,
                             DIRECTMANIPULATION_STATUS previous) {
    QETouchpad *p = (QETouchpad *)self;
    if (!p->hwnd || current == previous) return S_OK;
    p->moving = current == DIRECTMANIPULATION_RUNNING || current == DIRECTMANIPULATION_INERTIA;
    if (current == DIRECTMANIPULATION_READY && (p->x || p->y)) {
        // Recenter between gestures. Never deliver the reset as a reverse pan.
        RECT r;
        if (SUCCEEDED(IDirectManipulationViewport_GetViewportRect(view, &r)) &&
            SUCCEEDED(IDirectManipulationViewport_ZoomToRect(view, 0, 0, r.right, r.bottom, FALSE)))
            p->x = p->y = 0;
    }
    return S_OK;
}
static HRESULT WINAPI viewportUpdated(Events *self, Viewport *view) { return S_OK; }
static HRESULT WINAPI contentUpdated(Events *self, Viewport *view, IDirectManipulationContent *content) {
    QETouchpad *p = (QETouchpad *)self;
    float m[6];
    if (p->hwnd && p->moving && SUCCEEDED(IDirectManipulationContent_GetContentTransform(content, m, 6))) {
        p->dx += m[4] - p->x;
        p->dy += m[5] - p->y;
        p->x = m[4];
        p->y = m[5];
    }
    return S_OK;
}
static IDirectManipulationViewportEventHandlerVtbl eventsVT = {
    query, retain, release, status, viewportUpdated, contentUpdated
};
static IDirectManipulationInteractionEventHandlerVtbl interactionVT = {
    interactionQuery, interactionRetain, interactionRelease, interaction
};

static LRESULT CALLBACK touchpadMessage(HWND hwnd, UINT msg, WPARAM w, LPARAM l,
                                        UINT_PTR id, DWORD_PTR data) {
    QETouchpad *p = (QETouchpad *)data;
    if (msg == DM_POINTERHITTEST) {
        UINT32 pointer = GET_POINTERID_WPARAM(w);
        POINTER_INPUT_TYPE type;
        if (GetPointerType(pointer, &type) && type == PT_TOUCHPAD &&
            SUCCEEDED(IDirectManipulationViewport_SetContact(p->view, pointer)))
            return 0;
    } else if (msg == WM_SIZE && w != SIZE_MINIMIZED) {
        RECT r;
        if (GetClientRect(hwnd, &r)) {
            IDirectManipulationViewport_Stop(p->view);
            IDirectManipulationViewport_SetViewportRect(p->view, &r);
        }
    }
    return DefSubclassProc(hwnd, msg, w, l);
}

void removeTouchpad(QETouchpad *p) {
    if (!p) return;
    HWND hwnd = p->hwnd;
    p->hwnd = NULL;
    RemoveWindowSubclass(hwnd, touchpadMessage, 0);
    if (p->view) {
        if (p->registered) IDirectManipulationViewport_RemoveEventHandler(p->view, p->cookie);
        IDirectManipulationViewport_Abandon(p->view);
        IDirectManipulationViewport_Release(p->view);
    }
    if (p->updates) IDirectManipulationUpdateManager_Release(p->updates);
    if (p->manager) {
        IDirectManipulationManager_Deactivate(p->manager, hwnd);
        IDirectManipulationManager_Release(p->manager);
    }
    release(&p->events);
    CoUninitialize();
}

QETouchpad *installTouchpad(SDL_Window *win) {
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (!SDL_GetWindowWMInfo(win, &info) || info.subsystem != SDL_SYSWM_WINDOWS) return NULL;
    HWND hwnd = info.info.win.window;
    RECT r;
    if (!GetClientRect(hwnd, &r) || FAILED(CoInitializeEx(NULL, COINIT_APARTMENTTHREADED))) return NULL;
    QETouchpad *p = calloc(1, sizeof(*p));
    if (!p) {
        CoUninitialize();
        return NULL;
    }
    p->events.lpVtbl = &eventsVT;
    p->interaction.lpVtbl = &interactionVT;
    p->refs = 1;
    p->hwnd = hwnd;
    DIRECTMANIPULATION_CONFIGURATION config = DIRECTMANIPULATION_CONFIGURATION_INTERACTION |
        DIRECTMANIPULATION_CONFIGURATION_TRANSLATION_X | DIRECTMANIPULATION_CONFIGURATION_TRANSLATION_Y |
        DIRECTMANIPULATION_CONFIGURATION_TRANSLATION_INERTIA;
    if (FAILED(CoCreateInstance(&CLSID_DirectManipulationManager, NULL, CLSCTX_INPROC_SERVER,
                                &IID_IDirectManipulationManager, (void **)&p->manager)) ||
        FAILED(IDirectManipulationManager_GetUpdateManager(p->manager, &IID_IDirectManipulationUpdateManager,
                                                          (void **)&p->updates)) ||
        FAILED(IDirectManipulationManager_CreateViewport(p->manager, NULL, hwnd,
                                                        &IID_IDirectManipulationViewport, (void **)&p->view)) ||
        FAILED(IDirectManipulationViewport_ActivateConfiguration(p->view, config)) ||
        FAILED(IDirectManipulationViewport_SetViewportOptions(p->view, DIRECTMANIPULATION_VIEWPORT_OPTIONS_MANUALUPDATE)) ||
        FAILED(IDirectManipulationViewport_SetViewportRect(p->view, &r)) ||
        FAILED(IDirectManipulationViewport_AddEventHandler(p->view, hwnd, &p->events, &p->cookie)))
        goto failed;
    p->registered = 1;
    if (FAILED(IDirectManipulationManager_Activate(p->manager, hwnd)) ||
        FAILED(IDirectManipulationViewport_Enable(p->view)) ||
        FAILED(IDirectManipulationUpdateManager_Update(p->updates, NULL)) ||
        !SetWindowSubclass(hwnd, touchpadMessage, 0, (DWORD_PTR)p))
        goto failed;
    return p;
failed:
    removeTouchpad(p);
    return NULL;
}

// Keep the float deltas out of SDL_PushEvent. sdl2-compat reconstructs
// injected wheel events using their integer fields.
int readTouchpad(QETouchpad *p, int *timeout, int *x, int *y, float *dx, float *dy) {
    if (p->active) {
        Uint32 now = SDL_GetTicks();
        if (SDL_TICKS_PASSED(now, p->next)) {
            p->next = now + 4;
            if (FAILED(IDirectManipulationUpdateManager_Update(p->updates, NULL))) p->active = 0;
        }
        if (*timeout > 4) *timeout = 4;
    }
    if (!p->dx && !p->dy) return 0;
    *x = p->cursor.x;
    *y = p->cursor.y;
    *dx = p->dx;
    *dy = p->dy;
    p->dx = p->dy = 0;
    return 1;
}
