// Prefer Windows 11 precision touchpad frames. Older desktops can offer
// contacts through Direct Manipulation. Never run both gesture recognizers
// on one window. SDL still handles wheels, pens and touchscreens.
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
#include <interactioncontext.h>
#include <stdlib.h>

// These APIs are newer than the MinGW headers and may be absent at runtime.
#ifndef WM_STOPINERTIA
#define WM_STOPINERTIA 0x023B
#define WM_ENDINERTIA  0x023C
#endif
typedef BOOL (WINAPI *RegisterPad)(HWND, BOOL);
typedef BOOL (WINAPI *ReportInertia)(HWND, BOOL);
typedef BOOL (WINAPI *FrameHistory)(UINT32, UINT32 *, UINT32 *, POINTER_TOUCH_INFO *);
typedef HRESULT (WINAPI *ProcessFrames)(HINTERACTIONCONTEXT, UINT32, UINT32, const POINTER_TYPE_INFO *);

typedef IDirectManipulationViewportEventHandler Events;
typedef IDirectManipulationInteractionEventHandler Interaction;
typedef IDirectManipulationViewport Viewport;
typedef struct QuackTouchpad {
    Events events;
    Interaction interaction;
    LONG refs;
    HWND hwnd;
    HINTERACTIONCONTEXT context;
    RegisterPad registerPad;
    ReportInertia reportInertia;
    FrameHistory history;
    ProcessFrames process;
    IDirectManipulationManager *manager;
    IDirectManipulationUpdateManager *updates;
    Viewport *view;
    DWORD cookie;
    int registered, active, pinch, pending;
    POINT cursor;
    float x, y, dx, dy;
    Uint32 next;
} QuackTouchpad;

const char *touchpadSource(QuackTouchpad *p) {
    return !p ? "wheel" : p->context ? "PrecisionTouchpad" : "DirectManipulation";
}

static void captureCursor(QuackTouchpad *p) {
    GetCursorPos(&p->cursor);
    ScreenToClient(p->hwnd, &p->cursor);
}

static void wakeInput(void) {
    SDL_Event wake = {.type = SDL_USEREVENT};
    SDL_PushEvent(&wake);
}

static void inertia(QuackTouchpad *p, int active) {
    if (p->active == active) return;
    p->active = active;
    if (active) p->next = SDL_GetTicks() + 4;
    p->reportInertia(p->hwnd, active);
}

static void CALLBACK pan(void *data, const INTERACTION_CONTEXT_OUTPUT *out) {
    QuackTouchpad *p = data;
    if (!p->hwnd || out->interactionId != INTERACTION_ID_MANIPULATION) return;
    INTERACTION_FLAGS flags = out->interactionFlags;
    if (flags & INTERACTION_FLAG_BEGIN) captureCursor(p);
    if (!(flags & INTERACTION_FLAG_CANCEL)) {
        p->dx += out->arguments.manipulation.delta.translationX;
        p->dy += out->arguments.manipulation.delta.translationY;
    }
    inertia(p, (flags & INTERACTION_FLAG_INERTIA) && !(flags & (INTERACTION_FLAG_END | INTERACTION_FLAG_CANCEL)));
}

static int enableFrames(QuackTouchpad *p) {
    HMODULE user = GetModuleHandleW(L"user32.dll"), input = GetModuleHandleW(L"ninput.dll");
    if (!user || !input) return 0;
    p->registerPad = (RegisterPad)GetProcAddress(user, "RegisterTouchpadCapableWindow");
    p->history = (FrameHistory)GetProcAddress(user, "GetPointerFrameTouchpadInfoHistory");
    if (!p->registerPad || !p->history) return 0;
    // On build 26100 these two APIs are exported only by their documented
    // ordinals. Check for the named touchpad APIs before using those slots.
    p->reportInertia = (ReportInertia)GetProcAddress(user, MAKEINTRESOURCEA(2695)); // ReportWindowContentInertia
    p->process = (ProcessFrames)GetProcAddress(input, MAKEINTRESOURCEA(2507)); // ProcessPointerFramesInteractionContext2
    if (!p->reportInertia || !p->process) return 0;
    INTERACTION_CONTEXT_CONFIGURATION cfg = {
        INTERACTION_ID_MANIPULATION, INTERACTION_CONFIGURATION_FLAG_MANIPULATION |
        INTERACTION_CONFIGURATION_FLAG_MANIPULATION_TRANSLATION_X |
        INTERACTION_CONFIGURATION_FLAG_MANIPULATION_TRANSLATION_Y |
        INTERACTION_CONFIGURATION_FLAG_MANIPULATION_TRANSLATION_INERTIA
    };
    HINTERACTIONCONTEXT ctx;
    if (FAILED(CreateInteractionContext(&ctx))) return 0;
    // Let Windows apply the user's pan direction and screen scale. Quack
    // does its own axis lock, so don't also enable the system's rails.
    if (FAILED(SetInteractionConfigurationInteractionContext(ctx, 1, &cfg)) ||
        FAILED(SetPropertyInteractionContext(ctx, INTERACTION_CONTEXT_PROPERTY_MEASUREMENT_UNITS, 1)) ||
        FAILED(SetPropertyInteractionContext(ctx, INTERACTION_CONTEXT_PROPERTY_FILTER_POINTERS, FALSE)) ||
        FAILED(RegisterOutputCallbackInteractionContext(ctx, pan, p)) ||
        !p->registerPad(p->hwnd, TRUE)) {
        DestroyInteractionContext(ctx);
        return 0;
    }
    p->context = ctx;
    return 1;
}

// Each coalesced frame contains all contacts. Feed the complete history to
// Windows once, including the extra touch fields needed to recognize pans.
static int readFrames(QuackTouchpad *p, UINT32 id) {
    UINT32 frames = 0, contacts = 0;
    if (!p->history(id, &frames, &contacts, NULL) || !frames || !contacts) return 0;
    size_t n = (size_t)frames * contacts;
    if (n > SIZE_MAX / (sizeof(POINTER_TOUCH_INFO) + sizeof(POINTER_TYPE_INFO))) return 0;
    POINTER_TOUCH_INFO local[16], *touch = local;
    POINTER_TYPE_INFO packets[16], *typed = packets;
    if (n > SDL_arraysize(local)) {
        touch = malloc(n * (sizeof(*touch) + sizeof(*typed)));
        if (!touch) return 0;
        typed = (POINTER_TYPE_INFO *)(touch + n);
    }
    int ok = p->history(id, &frames, &contacts, touch) && n == (size_t)frames * contacts;
    if (ok) {
        for (size_t i = 0; i < n; i++) {
            typed[i].type = PT_TOUCHPAD;
            typed[i].touchInfo = touch[i];
        }
        ok = SUCCEEDED(p->process(p->context, frames, contacts, typed));
    }
    if (touch != local) free(touch);
    return ok;
}

static ULONG WINAPI retain(Events *self) {
    return InterlockedIncrement(&((QuackTouchpad *)self)->refs);
}
static ULONG WINAPI release(Events *self) {
    ULONG refs = InterlockedDecrement(&((QuackTouchpad *)self)->refs);
    if (!refs) free(self);
    return refs;
}
static HRESULT WINAPI query(Events *self, REFIID id, void **out) {
    if (!out) return E_POINTER;
    if (IsEqualIID(id, &IID_IUnknown) || IsEqualIID(id, &IID_IDirectManipulationViewportEventHandler))
        *out = self;
    else if (IsEqualIID(id, &IID_IDirectManipulationInteractionEventHandler))
        *out = &((QuackTouchpad *)self)->interaction;
    else {
        *out = NULL;
        return E_NOINTERFACE;
    }
    retain(self);
    return S_OK;
}

#define OWNER(i) CONTAINING_RECORD(i, QuackTouchpad, interaction)
static ULONG WINAPI interactionRetain(Interaction *i) { return retain(&OWNER(i)->events); }
static ULONG WINAPI interactionRelease(Interaction *i) { return release(&OWNER(i)->events); }
static HRESULT WINAPI interactionQuery(Interaction *i, REFIID id, void **out) {
    return query(&OWNER(i)->events, id, out);
}

// Interaction notifications arrive on the window thread even while manual
// updates are asleep. Wake SDL once, then poll only during this gesture.
static HRESULT WINAPI interaction(Interaction *i, IDirectManipulationViewport2 *view,
                                  DIRECTMANIPULATION_INTERACTION_TYPE type) {
    QuackTouchpad *p = OWNER(i);
    if (!p->hwnd) return S_OK;
    if (type == DIRECTMANIPULATION_INTERACTION_BEGIN) {
        p->active = 1;
        p->next = SDL_GetTicks();
        captureCursor(p);
        wakeInput();
    } else if (type == DIRECTMANIPULATION_INTERACTION_END) {
        p->active = 0;
        p->pending = 1;
        wakeInput();
    }
    return S_OK;
}

static HRESULT WINAPI status(Events *self, Viewport *view, DIRECTMANIPULATION_STATUS current,
                             DIRECTMANIPULATION_STATUS previous) {
    QuackTouchpad *p = (QuackTouchpad *)self;
    if (!p->hwnd || current == previous) return S_OK;
    if (current == DIRECTMANIPULATION_READY && (p->x || p->y || p->pinch)) {
        // Recenter between gestures. Never deliver the reset as a reverse pan.
        RECT r;
        if (SUCCEEDED(IDirectManipulationViewport_GetViewportRect(view, &r)) &&
            SUCCEEDED(IDirectManipulationViewport_ZoomToRect(view, 0, 0, r.right, r.bottom, FALSE))) {
            p->x = p->y = 0;
            p->pinch = 0;
        }
    }
    return S_OK;
}
static HRESULT WINAPI viewportUpdated(Events *self, Viewport *view) { return S_OK; }
static HRESULT WINAPI contentUpdated(Events *self, Viewport *view, IDirectManipulationContent *content) {
    QuackTouchpad *p = (QuackTouchpad *)self;
    float m[6];
    // The first content update can precede RUNNING. Use the cumulative
    // transform directly, excluding the moving origin of a pinch.
    if (!p->hwnd || FAILED(IDirectManipulationContent_GetContentTransform(content, m, 6)) || m[0] == 0)
        return S_OK;
    if (m[0] < 0.99999f || m[0] > 1.00001f) p->pinch = 1;
    if (!p->pinch) {
        p->dx += m[4] - p->x;
        p->dy += m[5] - p->y;
    }
    p->x = m[4];
    p->y = m[5];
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
    QuackTouchpad *p = (QuackTouchpad *)data;
    if (p->context) {
        if (msg == WM_POINTERDOWN || msg == WM_POINTERUPDATE || msg == WM_POINTERUP) {
            UINT32 pointer = GET_POINTERID_WPARAM(w);
            POINTER_INPUT_TYPE type;
            if (GetPointerType(pointer, &type) && type == PT_TOUCHPAD) {
                int waiting = !p->dx && !p->dy && !p->active;
                if (readFrames(p, pointer)) {
                    SkipPointerFrameMessages(pointer);
                    if (waiting && (p->dx || p->dy || p->active)) wakeInput();
                    return 0;
                }
                // Allow DefWindowProc to translate an unreadable gesture.
                StopInteractionContext(p->context);
                inertia(p, 0);
            }
        } else if (msg == WM_STOPINERTIA || msg == WM_ENDINERTIA) {
            StopInteractionContext(p->context);
            inertia(p, 0);
            return 0;
        }
    } else if (msg == DM_POINTERHITTEST || msg == WM_POINTERDOWN) {
        UINT32 pointer = GET_POINTERID_WPARAM(w);
        POINTER_INPUT_TYPE type;
        if (GetPointerType(pointer, &type) && type == PT_TOUCHPAD &&
            SUCCEEDED(IDirectManipulationViewport_SetContact(p->view, pointer))) {
            // Prime the manual viewport even if BEGIN hasn't arrived yet.
            if (!p->active) {
                captureCursor(p);
                p->pending = 1;
                wakeInput();
            }
            return 0;
        }
    } else if (msg == WM_SIZE && w != SIZE_MINIMIZED) {
        RECT r;
        if (GetClientRect(hwnd, &r)) {
            IDirectManipulationViewport_Stop(p->view);
            IDirectManipulationViewport_SetViewportRect(p->view, &r);
        }
    }
    return DefSubclassProc(hwnd, msg, w, l);
}

void removeTouchpad(QuackTouchpad *p) {
    if (!p) return;
    HWND hwnd = p->hwnd;
    if (p->context) {
        inertia(p, 0);
        p->registerPad(hwnd, FALSE);
    }
    p->hwnd = NULL;
    RemoveWindowSubclass(hwnd, touchpadMessage, 0);
    if (p->context) DestroyInteractionContext(p->context);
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

static QuackTouchpad *createTouchpad(SDL_Window *win, int tryFrames) {
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (!SDL_GetWindowWMInfo(win, &info) || info.subsystem != SDL_SYSWM_WINDOWS) return NULL;
    HWND hwnd = info.info.win.window;
    RECT r;
    if (!GetClientRect(hwnd, &r) || FAILED(CoInitializeEx(NULL, COINIT_APARTMENTTHREADED))) return NULL;
    QuackTouchpad *p = calloc(1, sizeof(*p));
    if (!p) {
        CoUninitialize();
        return NULL;
    }
    p->events.lpVtbl = &eventsVT;
    p->interaction.lpVtbl = &interactionVT;
    p->refs = 1;
    p->hwnd = hwnd;
    if (tryFrames && enableFrames(p)) {
        if (!SetWindowSubclass(hwnd, touchpadMessage, 0, (DWORD_PTR)p)) goto failed;
        return p;
    }
    DIRECTMANIPULATION_CONFIGURATION config = DIRECTMANIPULATION_CONFIGURATION_INTERACTION |
        DIRECTMANIPULATION_CONFIGURATION_TRANSLATION_X | DIRECTMANIPULATION_CONFIGURATION_TRANSLATION_Y |
        DIRECTMANIPULATION_CONFIGURATION_TRANSLATION_INERTIA |
        DIRECTMANIPULATION_CONFIGURATION_RAILS_X | DIRECTMANIPULATION_CONFIGURATION_RAILS_Y |
        DIRECTMANIPULATION_CONFIGURATION_SCALING;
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

QuackTouchpad *installTouchpad(SDL_Window *win) {
    return createTouchpad(win, 1);
}

// Wake SDL for fresh frames, but keep pixel deltas separate from wheel units.
// Only poll while Direct Manipulation or native inertia needs updates.
int readTouchpad(QuackTouchpad *p, int *timeout, int *x, int *y, float *dx, float *dy) {
    if (p->active || p->pending) {
        Uint32 now = SDL_GetTicks();
        if (p->pending || SDL_TICKS_PASSED(now, p->next)) {
            p->pending = 0;
            p->next = now + 4;
            if (p->context) {
                if (FAILED(ProcessInertiaInteractionContext(p->context))) inertia(p, 0);
            } else if (FAILED(IDirectManipulationUpdateManager_Update(p->updates, NULL))) {
                p->active = 0;
            }
        }
        if (p->active && *timeout > 4) *timeout = 4;
    }
    if (!p->dx && !p->dy) return 0;
    *x = p->cursor.x;
    *y = p->cursor.y;
    *dx = p->dx;
    *dy = p->dy;
    p->dx = p->dy = 0;
    return 1;
}
