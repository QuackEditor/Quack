package main

/*
#include <SDL3/SDL.h>

bool macResizeCovered(SDL_Window *win);
extern void redrawMacWindow(uintptr_t handle, SDL_WindowID id, bool live);

static bool SDLCALL macRedraw(void *data, SDL_Event *event) {
    // Cocoa has updated the GL drawable here. Waiting for SDL's next
    // live-resize timer tick can leave a stretched frame on screen.
    bool resize = event->type == SDL_EVENT_WINDOW_PIXEL_SIZE_CHANGED;
    bool expose = event->type == SDL_EVENT_WINDOW_EXPOSED;
    if ((resize || expose || event->type == SDL_EVENT_WINDOW_FOCUS_LOST ||
         event->type == SDL_EVENT_WINDOW_FOCUS_GAINED) && SDL_IsMainThread()) {
        redrawMacWindow((uintptr_t)data, event->window.windowID, resize || (expose && event->window.data1 != 0));
    }
    return true;
}

static bool watchMacRedraw(uintptr_t handle) {
    return SDL_AddEventWatch(macRedraw, (void *)handle);
}
static void unwatchMacRedraw(uintptr_t handle) {
    SDL_RemoveEventWatch(macRedraw, (void *)handle);
}
*/
import "C"

import "runtime/cgo"

// Each project gets its own app, even though it reuses the welcome window.
func (a *app) watchRedraw() func() {
	h := cgo.NewHandle(a)
	if !C.watchMacRedraw(C.uintptr_t(h)) {
		h.Delete()
		return func() {}
	}
	return func() {
		C.unwatchMacRedraw(C.uintptr_t(h))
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
	if C.SDL_GetWindowFlags(w.handle)&(C.SDL_WINDOW_HIDDEN|C.SDL_WINDOW_MINIMIZED) != 0 {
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
	} else if !live && !C.macResizeCovered(w.handle) {
		// Either key-window transition can arrive without an expose.
		// Restore the frame before the queued focus event checks disk.
		// Unchanged ticks of SDL's move/resize timer need no swap.
		if a.splitFrame {
			a.render()
		} else {
			a.replayFrame()
		}
	}
}
