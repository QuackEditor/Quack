package main

/*
#include <SDL3/SDL.h>

extern void redrawMacWindow(uintptr_t handle, SDL_WindowID id, bool live);

static bool SDLCALL macExpose(void *data, SDL_Event *event) {
    if (event->type == SDL_EVENT_WINDOW_EXPOSED && SDL_IsMainThread()) {
        redrawMacWindow((uintptr_t)data, event->window.windowID, event->window.data1 != 0);
    }
    return true;
}

static bool watchExpose(uintptr_t handle) {
    return SDL_AddEventWatch(macExpose, (void *)handle);
}
static void unwatchExpose(uintptr_t handle) {
    SDL_RemoveEventWatch(macExpose, (void *)handle);
}
*/
import "C"

import "runtime/cgo"

// Each project gets its own app, even though it reuses the welcome window.
func (a *app) watchRedraw() func() {
	h := cgo.NewHandle(a)
	if !C.watchExpose(C.uintptr_t(h)) {
		h.Delete()
		return func() {}
	}
	return func() {
		C.unwatchExpose(C.uintptr_t(h))
		h.Delete()
	}
}

// AppKit can expose the GL surface before SDL's wait returns. During a
// live resize that wait can last until mouse-up. Only draw inside the
// event pump, never recursively from layout, a swap or a project switch.
//
//export redrawMacWindow
func redrawMacWindow(handle C.uintptr_t, id C.SDL_WindowID, live C.bool) {
	a := cgo.Handle(handle).Value().(*app)
	w := a.win
	if !w.inEventWait || id != C.SDL_GetWindowID(w.handle) || C.SDL_GL_GetCurrentContext() != w.context {
		return
	}
	w.inEventWait = false
	defer func() { w.inEventWait = true }()

	var width, height C.int
	if !C.SDL_GetWindowSizeInPixels(w.handle, &width, &height) || width <= 0 || height <= 0 {
		return
	}
	if int(width) != w.pixelW || int(height) != w.pixelH {
		w.titleHeight = 0
		a.render()
	} else if !live {
		// Restore the last frame on exposure before refocus checks disk.
		// Ignore unchanged ticks of SDL's move/resize timer.
		if a.splitFrame {
			a.render()
		} else {
			a.replayFrame()
		}
	}
}
