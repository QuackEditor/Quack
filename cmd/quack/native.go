package main

/*
// Linux editors run go list outside Make. Look in the checkout first,
// then the usual compiler paths. Make can also select a custom prefix.
#cgo linux,!sdl3pkgconfig CFLAGS: -I${SRCDIR}/../../.sdl3/include
#cgo linux,!sdl3pkgconfig LDFLAGS: -L${SRCDIR}/../../.sdl3/lib -Wl,-rpath,${SRCDIR}/../../.sdl3/lib -lSDL3
#cgo !linux sdl3pkgconfig pkg-config: sdl3
#cgo linux freebsd netbsd openbsd pkg-config: gl xext
#cgo freebsd netbsd openbsd pkg-config: x11
#cgo linux pkg-config: xi wayland-client
#cgo darwin LDFLAGS: -framework OpenGL -framework AppKit -framework QuartzCore -framework IOSurface
#cgo windows LDFLAGS: -lopengl32 -lcomctl32 -ldwmapi -lninput
#define SDL_MAIN_HANDLED
#define GL_GLEXT_PROTOTYPES 1
#include <SDL3/SDL.h>
#include <SDL3/SDL_main.h>
#include <string.h>
#ifdef __APPLE__
#define GL_SILENCE_DEPRECATION
#include <OpenGL/gl3.h>
void installMacMenu(const char *version, Uint32 settingsEvent);
int hasMacBundleIcon(void);
void layoutMacTitleBar(SDL_Window *win, int height);
bool beginMacProjectFrame(SDL_Window *win, SDL_Rect b);
void endMacProjectFrame(void);
void swapWindow(SDL_Window *win, int width, int height);
#define QUACK_CONTROL (SDL_KMOD_CTRL | SDL_KMOD_GUI)
#else
#ifdef _WIN32
// opengl32.dll exports GL 1.1. Later entry points are local wrappers.
#include <GL/gl.h>
#include <SDL3/SDL_opengl_glext.h>
#else
#include <SDL3/SDL_opengl.h>
#endif
static void installMacMenu(const char *version, Uint32 settingsEvent) {}
static int hasMacBundleIcon(void) { return 0; }
static void layoutMacTitleBar(SDL_Window *win, int height) {}
static bool beginMacProjectFrame(SDL_Window *win, SDL_Rect b) { return false; }
static void endMacProjectFrame(void) {}
static void swapWindow(SDL_Window *win, int width, int height) { SDL_GL_SwapWindow(win); }
#define QUACK_CONTROL SDL_KMOD_CTRL
#endif
typedef struct QuackTouchpad QuackTouchpad;
#ifdef _WIN32
#include <windows.h>
const char *quackLoadOpenGL(void);
QuackTouchpad *installTouchpad(SDL_Window *);
const char *touchpadSource(QuackTouchpad *);
void removeTouchpad(QuackTouchpad *);
int readTouchpad(QuackTouchpad *, int *, int *, int *, float *, float *);
#else
static const char *quackLoadOpenGL(void) { return NULL; }
static QuackTouchpad *installTouchpad(SDL_Window *win) { return NULL; }
static const char *touchpadSource(QuackTouchpad *p) { return ""; }
static void removeTouchpad(QuackTouchpad *p) {}
#endif
#include <stdlib.h>
#ifdef __GLIBC__
#include <malloc.h>
#endif
#include "window_x11.h"
#include "window_corners.h"
#include "window_windows.h"

// A GL 3.3 context may have the ES2 compatibility extension. A non-null
// proc address alone does not guarantee that the current driver supports it.
static int releaseCompiler(void) {
 GLint major=0, minor=0;
 glGetIntegerv(GL_MAJOR_VERSION, &major);
 glGetIntegerv(GL_MINOR_VERSION, &minor);
 if((major<4 || (major==4 && minor<1)) && !SDL_GL_ExtensionSupported("GL_ARB_ES2_compatibility")) return 0;
#ifdef _WIN32
 typedef void (APIENTRY *Release)(void);
#else
 typedef void (*Release)(void);
#endif
 Release release=(Release)SDL_GL_GetProcAddress("glReleaseShaderCompiler");
 if(!release) return 0;
 release();
#ifdef __GLIBC__
 return 1;
#else
 return 0;
#endif
}
#if defined(__linux__) && defined(__GLIBC__)
void trimLLVMText(void);
#endif
static void trimCompilerMemory(bool mesaIntel) {
#ifdef __GLIBC__
 malloc_trim(0);
#ifdef __linux__
 if (mesaIntel) trimLLVMText();
#endif
#endif
}

static void allowForeground(int pid) {
#ifdef _WIN32
 AllowSetForegroundWindow(pid);
#endif
}

static bool postRaise(uintptr_t file) {
 SDL_Event e = { .type = SDL_EVENT_USER };
 e.user.data1 = (void *)file;
 return SDL_PushEvent(&e);
}

static void postWake(void) {
 SDL_Event e = { .type = SDL_EVENT_USER + 1 };
 SDL_PushEvent(&e);
}

static void desktopGLOnly(void) {
 SDL_SetHint("QUACK_GLX_DESKTOP_ONLY", "1");
}

static bool initVideo(void) {
 SDL_SetMainReady();
 SDL_SetAppMetadata("Quack", NULL, "quack");
 return SDL_Init(SDL_INIT_VIDEO);
}

// SDL keeps this callback and its data for the lifetime of the window.
// Coordinates here are SDL window units, independent of the GL drawable.
typedef struct { SDL_Rect drag, side, arrow; int edge; Corners corners; } Frame;
static SDL_HitTestResult SDLCALL frameHit(SDL_Window *win, const SDL_Point *p, void *data) {
 const Frame *f = data;
 SDL_WindowFlags flags = SDL_GetWindowFlags(win);
 if ((flags & SDL_WINDOW_FULLSCREEN) || SDL_PointInRect(p, &f->arrow)) return SDL_HITTEST_NORMAL;
 if (!(flags & SDL_WINDOW_MAXIMIZED)) {
  int w, h;
  SDL_GetWindowSize(win, &w, &h);
  // Keep the diagonal grips reachable after clipping the outermost pixels.
  int grip = 2*f->edge;
  if (p->y < grip || p->y >= h-grip) {
   if (p->x < grip) return p->y < grip ? SDL_HITTEST_RESIZE_TOPLEFT : SDL_HITTEST_RESIZE_BOTTOMLEFT;
   if (p->x >= w-grip) return p->y < grip ? SDL_HITTEST_RESIZE_TOPRIGHT : SDL_HITTEST_RESIZE_BOTTOMRIGHT;
  }
  if (p->y < f->edge) return SDL_HITTEST_RESIZE_TOP;
  if (p->y >= h-f->edge) return SDL_HITTEST_RESIZE_BOTTOM;
  if (p->x < f->edge) return SDL_HITTEST_RESIZE_LEFT;
  if (p->x >= w-f->edge) return SDL_HITTEST_RESIZE_RIGHT;
 }
#ifdef _WIN32
 // HTCAPTION would send a right click beside the tabs to the system menu.
 if (SDL_PointInRect(p, &f->drag) &&
     (GetAsyncKeyState(GetSystemMetrics(SM_SWAPBUTTON) ? VK_LBUTTON : VK_RBUTTON) & 0x8000))
  return SDL_HITTEST_NORMAL;
#endif
 bool drag = SDL_PointInRect(p, &f->drag) || SDL_PointInRect(p, &f->side);
#if !defined(_WIN32) && !defined(__APPLE__)
 // SDL would hand the first press to the window manager and hide double
 // clicks. The editor starts these moves itself, once the pointer moves.
 // Accept the press that focuses the window, as a native title bar does.
 static bool through;
 if (drag != through) {
  through = drag;
  SDL_SetHint(SDL_HINT_MOUSE_FOCUS_CLICKTHROUGH, drag ? "1" : "0");
 }
 drag = false;
#endif
 return drag ? SDL_HITTEST_DRAGGABLE : SDL_HITTEST_NORMAL;
}
static Frame *installFrame(SDL_Window *win, int edge) {
 Frame *f = calloc(1,sizeof(Frame));
 if (f) {
  f->edge = edge;
  if (SDL_SetWindowHitTest(win,frameHit,f)) return f;
  free(f);
 }
 // Keep system controls on drivers without native move/resize support.
 SDL_SetWindowBordered(win,true);
 return NULL;
}

#include "window_wayland.h"
#include "input.h"

static void sources(GLuint shader,const char *src){glShaderSource(shader,1,&src,NULL);}
static void setIcon(SDL_Window *win, int size, const void *pixels) {
 SDL_Surface *icon = SDL_CreateSurface(size, size, SDL_PIXELFORMAT_RGBA32);
 if (!icon) return;
 SDL_memcpy(icon->pixels, pixels, size*size*4);
 SDL_SetWindowIcon(win, icon);
 SDL_DestroySurface(icon);
}
static void attributes(uintptr_t offset){
 glVertexAttribPointer(0,4,GL_UNSIGNED_SHORT,GL_FALSE,16,(void*)offset);
 glVertexAttribPointer(1,2,GL_SHORT,GL_FALSE,16,(void*)(offset+8));
 glVertexAttribIPointer(2,1,GL_UNSIGNED_INT,16,(void*)(offset+12));
}
static void initAttributes(void){
 attributes(0);
 for(int i=0;i<3;i++){glEnableVertexAttribArray(i);glVertexAttribDivisor(i,1);}
}
// Same three instanced attributes as the UI, with the layout of pondShape.
static void pondAttributes(void){
 glVertexAttribPointer(0,4,GL_FLOAT,GL_FALSE,28,0);
 glVertexAttribPointer(1,2,GL_FLOAT,GL_FALSE,28,(void*)16);
 glVertexAttribIPointer(2,1,GL_UNSIGNED_INT,28,(void*)24);
}
static void surfaceBlend(void) {
#if defined(QUACK_X11) || defined(__APPLE__)
 // Translucent glyphs and overlays must not punch holes in the window.
 glBlendFuncSeparate(GL_SRC_ALPHA, GL_ONE_MINUS_SRC_ALPHA, GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
#endif
}
static void maskCorners(GLsizei count) {
 attributes((uintptr_t)count*16);
 glBlendFunc(GL_ZERO, GL_SRC_ALPHA);
 glDrawArraysInstanced(GL_TRIANGLE_STRIP, 0, 4, 4);
 surfaceBlend();
 attributes(0);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"runtime"
	"runtime/cgo"
	"strings"
	"time"
	"unsafe"
)

// A modal Settings window borrows the renderer and its GL resources.
// Keep all window-specific input and frame state with its native surface.
type windowSurface struct {
	handle      *C.SDL_Window
	frame       *C.Frame
	titleHeight int
	touchpad    *C.QuackTouchpad
	x11         *C.QuackX11
	resizeUntil time.Time
	wayland     *C.QuackWayland
	textArea    box
	dragAreas   [2]box
}

type window struct {
	windowSurface
	parent                  *windowSurface
	sounds                  soundPlayer
	webProgram              bool
	webThumbLoc             [4]C.GLint
	lastWebThumb            [4][4]float32
	style                   frameStyle
	macFramePending         bool
	maximizeAfterFrame      bool
	inEventWait             bool
	windowsFrame            C.WindowsFrame
	previousScale           scale
	touchpadSource          string
	lastScroll              string
	scrollDX, scrollDY      float64
	traceScroll             bool
	scrollClock             scrollClock
	compiler                compilerIdle
	portalParent            string
	context                 C.SDL_GLContext
	program, pondProgram    C.GLuint
	buffer, pondBuffer      C.GLuint
	pondScreen              C.GLint
	screen, caretFade       C.GLint
	lastFade                float32
	batchCount              C.GLsizei
	alpha, batchMask        bool
	mapSlots                int
	cursors                 [cursorCount]*C.SDL_Cursor
	cursor                  int
	renderer                string
	softwareGL              bool
	layoutScale, pixelScale scale
	followMonitor           bool
	pixelW, pixelH          int
}

const (
	evRaise       = C.SDL_EVENT_USER
	evSettings    = C.SDL_EVENT_USER + 2
	evQuit        = C.SDL_EVENT_QUIT
	evWindow      = C.QUACK_WINDOW
	evKey         = C.SDL_EVENT_KEY_DOWN
	evKeyUp       = C.SDL_EVENT_KEY_UP
	evText        = C.SDL_EVENT_TEXT_INPUT
	evMouse       = C.SDL_EVENT_MOUSE_MOTION
	evDown        = C.SDL_EVENT_MOUSE_BUTTON_DOWN
	evUp          = C.SDL_EVENT_MOUSE_BUTTON_UP
	evWheel       = C.SDL_EVENT_MOUSE_WHEEL
	focusGained   = C.SDL_EVENT_WINDOW_FOCUS_GAINED
	focusLost     = C.SDL_EVENT_WINDOW_FOCUS_LOST
	mouseEnter    = C.SDL_EVENT_WINDOW_MOUSE_ENTER
	mouseLeave    = C.SDL_EVENT_WINDOW_MOUSE_LEAVE
	windowHitTest = C.SDL_EVENT_WINDOW_HIT_TEST
	windowClose   = C.SDL_EVENT_WINDOW_CLOSE_REQUESTED
	windowResized = C.SDL_EVENT_WINDOW_RESIZED
	windowMoved   = C.SDL_EVENT_WINDOW_MOVED
	windowHidden  = C.SDL_EVENT_WINDOW_HIDDEN
	windowMini    = C.SDL_EVENT_WINDOW_MINIMIZED
)

type event struct {
	kind, x, y, button, clicks       int
	xOffsetPx, yOffsetPx             int
	resizeCursor                     int
	ctrl, shift, alt, command, altGr bool
	continuous                       bool
	repeat                           bool // the key is being held
	settled                          bool // replayed after a release, not a movement
	wheelTime, wheelDevice           uint32
	key, file                        string
	dx, dy                           float64
}

func (w *window) scrollInfo(c wheelCadence) string {
	if w.lastScroll == "" {
		return "Scroll to check the input Windows sends"
	}
	unit := "px"
	if w.lastScroll == "wheel" {
		unit = "steps"
	}
	info := fmt.Sprintf("Last input  ·  %s  ·  X %.4f  Y %.4f  %s", w.lastScroll, w.scrollDX, w.scrollDY, unit)
	if c.discrete && w.lastScroll == "wheel" {
		info += fmt.Sprintf("  ·  %.2f×", c.gain)
	}
	return info
}

// Give input priority. Reclaim the compiler after a quiet period and a
// long enough wait for animation and jobs to stop.
type compilerIdle struct {
	due  time.Time
	done bool
}

const (
	compilerQuiet = 3 * time.Second
	idleWaitMS    = 100
)

func (c *compilerIdle) timeout(ms int, now time.Time) int {
	if c.done || ms < idleWaitMS {
		return ms
	}
	if c.due.IsZero() {
		c.due = now.Add(compilerQuiet)
	}
	return clamp(int((c.due.Sub(now)+time.Millisecond-1)/time.Millisecond), idleWaitMS, ms)
}

func (c *compilerIdle) finish(ms int, timedOut bool, now time.Time) bool {
	if !timedOut {
		c.due = time.Time{}
		return false
	}
	if c.done || ms < idleWaitMS || c.due.IsZero() || now.Before(c.due) {
		return false
	}
	c.done = true
	return true
}

func (w *window) next(ms int) (event, bool) {
	if !w.resizeUntil.IsZero() {
		if left := time.Until(w.resizeUntil); left > 0 {
			ms = min(ms, int((left+time.Millisecond-1)/time.Millisecond))
		} else {
			if w.x11 != nil {
				C.endResizeX11(w.x11)
			}
			w.resizeUntil = time.Time{}
			ms = 0 // Let pollMinimap update wrapped lines after a width change.
		}
	}
	if !w.compiler.done {
		ms = w.compiler.timeout(ms, time.Now())
	}
	w.inEventWait = true
	r := C.pollInput(C.int(ms), w.handle, w.frame, w.touchpad)
	w.inEventWait = false
	if !w.compiler.done && w.compiler.finish(ms, r.kind == 0, time.Now()) {
		// GL calls belong on the window thread. Returning unused pages
		// needs no GL state and can finish while we service input.
		if C.releaseCompiler() != 0 {
			go C.trimCompilerMemory(C.bool(strings.HasPrefix(w.renderer, "Mesa Intel(R) ")))
		}
	}
	if r.kind <= 0 {
		return event{}, false
	}
	e := event{
		kind: int(r.kind), button: int(r.button), clicks: int(r.clicks), repeat: r.repeat != 0,
		x: w.layoutScale.logical(int(r.x)), y: w.layoutScale.logical(int(r.y)),
		ctrl: r.mod&C.QUACK_CONTROL != 0, shift: r.mod&C.SDL_KMOD_SHIFT != 0, alt: r.mod&C.SDL_KMOD_ALT != 0,
		dx: float64(r.scrollX), dy: float64(r.scrollY),
	}
	// Hit tests use logical coordinates. Keep the pixels lost to rounding
	// for overlays that follow the pointer between logical positions.
	if (r.x != 0 || r.y != 0) && w.layoutScale != 1 {
		ratio := w.pixelScale / w.layoutScale
		e.xOffsetPx = ratio.px(int(r.x)) - w.pixelScale.px(e.x)
		e.yOffsetPx = ratio.px(int(r.y)) - w.pixelScale.px(e.y)
	}
	e.altGr = r.mod&C.SDL_KMOD_MODE != 0 || r.mod&C.SDL_KMOD_RALT != 0 && e.ctrl
	if w.style == macFrame && r.mod&C.SDL_KMOD_GUI != 0 {
		e.command = true
	}
	if e.kind == C.SDL_EVENT_DISPLAY_CURRENT_MODE_CHANGED {
		w.updateRefreshRate()
	} else if e.kind == evWindow {
		if e.button == C.SDL_EVENT_WINDOW_DISPLAY_CHANGED {
			w.updateRefreshRate()
		}
		if w.followMonitor && (e.button == C.SDL_EVENT_WINDOW_DISPLAY_CHANGED || e.button == C.SDL_EVENT_WINDOW_DISPLAY_SCALE_CHANGED) {
			w.updateDPI()
		}
		if w.style == macFrame {
			switch e.button {
			case focusLost, focusGained, windowResized, C.SDL_EVENT_WINDOW_RESTORED,
				C.SDL_EVENT_WINDOW_MAXIMIZED, C.SDL_EVENT_WINDOW_SHOWN, C.SDL_EVENT_WINDOW_LEAVE_FULLSCREEN:
				// AppKit can reposition the controls on a key-window change
				// or resize. SDL also replaces the style on leaving fullscreen.
				w.titleHeight = 0
			}
		}
		w.updateCorners()
	} else if e.kind == evWheel {
		e.wheelTime = uint32(r.wheelTime)
		e.wheelDevice = uint32(r.wheelDevice)
		e.continuous = r.continuous != 0
		if w.touchpadSource != "" {
			w.lastScroll = "wheel"
			if r.continuous == C.QUACK_PAN_PIXELS {
				w.lastScroll = w.touchpadSource
			}
			w.scrollDX, w.scrollDY = e.dx, e.dy
			if w.traceScroll {
				fmt.Fprintf(traceOut, "scroll %dms %s dx=%.4f dy=%.4f\n", e.wheelTime, w.lastScroll, e.dx, e.dy)
			}
		} else if math.Trunc(e.dx) != e.dx || math.Trunc(e.dy) != e.dy {
			// SDL can also deliver fractional trackpad input without a device tag.
			e.continuous = true
		}
		if r.continuous == C.QUACK_PAN_PIXELS {
			e.panPixels(w.layoutScale)
		}
	} else if e.kind == C.SDL_EVENT_DROP_FILE && r.text != nil {
		// SDL's Cocoa delegate sends Launch Services URLs as file drops.
		if raw := C.GoString(r.text); strings.HasPrefix(raw, "quack://extensions/install?") {
			e.kind, e.file = evRaise, raw
		}
	} else if e.kind == evRaise && r.file != 0 {
		name := cgo.Handle(r.file)
		e.file = name.Value().(string)
		name.Delete()
	} else if e.kind == evKey || e.kind == evText {
		e.key = C.GoString(r.text)
	} else if e.kind == evMouse || e.kind == evUp {
		switch r.hit {
		case C.SDL_HITTEST_RESIZE_LEFT, C.SDL_HITTEST_RESIZE_RIGHT:
			e.resizeCursor = cursorWE
		case C.SDL_HITTEST_RESIZE_TOP, C.SDL_HITTEST_RESIZE_BOTTOM:
			e.resizeCursor = cursorNS
		case C.SDL_HITTEST_RESIZE_TOPLEFT, C.SDL_HITTEST_RESIZE_BOTTOMRIGHT:
			e.resizeCursor = cursorNWSE
		case C.SDL_HITTEST_RESIZE_TOPRIGHT, C.SDL_HITTEST_RESIZE_BOTTOMLEFT:
			e.resizeCursor = cursorNESW
		}
	}
	return e, true
}

const (
	cursorArrow = iota
	cursorText
	cursorHand
	cursorWE
	cursorNS
	cursorNWSE
	cursorNESW
	cursorMove
	cursorCount
)

// SDL starts with its default arrow. Create and cache other pointer
// shapes on first use, outside the initial window and GL setup.
var systemCursorKinds = [cursorCount]C.SDL_SystemCursor{
	cursorArrow: C.SDL_SYSTEM_CURSOR_DEFAULT, cursorText: C.SDL_SYSTEM_CURSOR_TEXT,
	cursorHand: C.SDL_SYSTEM_CURSOR_POINTER, cursorWE: C.SDL_SYSTEM_CURSOR_EW_RESIZE,
	cursorNS: C.SDL_SYSTEM_CURSOR_NS_RESIZE, cursorNWSE: C.SDL_SYSTEM_CURSOR_NWSE_RESIZE,
	cursorNESW: C.SDL_SYSTEM_CURSOR_NESW_RESIZE, cursorMove: C.SDL_SYSTEM_CURSOR_MOVE,
}

func (w *window) pointer(n int) {
	if w.cursor != n {
		if w.cursors[n] == nil && w.handle != nil {
			w.cursors[n] = C.SDL_CreateSystemCursor(systemCursorKinds[n])
		}
		if w.cursors[n] != nil {
			C.SDL_SetCursor(w.cursors[n])
		}
		w.cursor = n
	}
}
func (w *window) layoutTitleBar(height int) {
	if w.style == macFrame && w.titleHeight != height {
		C.layoutMacTitleBar(w.handle, C.int(w.layoutScale.px(height)))
		w.titleHeight = height
	}
}

func (w *window) setFrameAreas(area, side, arrow box) {
	w.dragAreas = [2]box{area, side}
	if w.frame != nil {
		rect := func(b box) C.SDL_Rect {
			b = w.layoutScale.rect(b)
			return C.SDL_Rect{x: C.int(b.x), y: C.int(b.y), w: C.int(b.w), h: C.int(b.h)}
		}
		w.frame.drag = rect(area)
		w.frame.side = rect(side)
		w.frame.arrow = rect(arrow)
	}
}

func (w *window) moveWithPointer(x, y int) bool {
	if w == nil || w.handle == nil {
		return false
	}
	if C.SDL_GetWindowFlags(w.handle)&C.SDL_WINDOW_FULLSCREEN != 0 {
		return true
	}
	w.pointer(cursorArrow)
	if w.wayland != nil {
		C.moveWayland(w.handle, w.wayland)
		return true
	}
	x, y = w.layoutScale.px(x), w.layoutScale.px(y)
	if moved := C.moveWindowX11(w.handle, C.int(x), C.int(y)); moved >= 0 {
		return moved != 0
	}
	if w.maximized() {
		C.SDL_RestoreWindow(w.handle)
	}
	var mx, my C.float
	C.SDL_GetGlobalMouseState(&mx, &my)
	C.SDL_SetWindowPosition(w.handle, C.int(mx)-C.int(x), C.int(my)-C.int(y))
	return false
}

func (w *window) maximized() bool {
	return w.windowsFrame.framebuffer == 0 && C.SDL_GetWindowFlags(w.handle)&(C.SDL_WINDOW_MAXIMIZED|C.SDL_WINDOW_FULLSCREEN) != 0
}

func (w *window) toggleFullscreen() {
	_, full, _ := w.placement()
	C.SDL_SetWindowFullscreen(w.handle, C.bool(!full))
}

func (w *window) placement() (maximized, fullscreen, minimized bool) {
	flags := C.SDL_GetWindowFlags(w.handle)
	return flags&C.SDL_WINDOW_MAXIMIZED != 0, flags&C.SDL_WINDOW_FULLSCREEN != 0, flags&C.SDL_WINDOW_MINIMIZED != 0
}

func (w *window) foreground() bool {
	flags := C.SDL_GetWindowFlags(w.handle)
	return flags&C.SDL_WINDOW_INPUT_FOCUS != 0 && flags&(C.SDL_WINDOW_HIDDEN|C.SDL_WINDOW_MINIMIZED) == 0
}

const windowRadius = 9

func (w *window) updateCorners() {
	if w.frame == nil || w.style == macFrame {
		return
	}
	r := w.layoutScale.px(windowRadius)
	if w.maximized() {
		r = 0
	}
	C.updateCorners(w.handle, &w.frame.corners, C.int(r), C._Bool(w.alpha))
}

func (w *window) toggleMaximize() {
	if w.parent != nil {
		return
	}
	if C.SDL_GetWindowFlags(w.handle)&C.SDL_WINDOW_FULLSCREEN != 0 {
		C.SDL_SetWindowFullscreen(w.handle, false)
	} else if w.maximized() {
		C.SDL_RestoreWindow(w.handle)
	} else {
		C.SDL_MaximizeWindow(w.handle)
	}
}
func (w *window) minimize() { C.SDL_MinimizeWindow(w.handle) }

func allowForeground(pid int) { C.allowForeground(C.int(pid)) }
func (w *window) raise()      { C.raiseProjectWindow(w.handle) }

// Break the SDL wait without activating the window or requesting a frame.
func postWake() { C.postWake() }

// A queued event owns its filename until the window thread consumes it.
func postRaise(file string) bool {
	if file == "" {
		return bool(C.postRaise(0))
	}
	name := cgo.NewHandle(file)
	if C.postRaise(C.uintptr_t(name)) {
		return true
	}
	name.Delete()
	return false
}

// Only Windows uses physical pixels for both layout and rendering while
// following monitor changes. Logical desktops scale via the drawable size.
func (w *window) updateDPI() {
	w.applyScale(scale(C.SDL_GetWindowDisplayScale(w.handle)))
}

func (w *window) applyScale(factor scale) {
	if factor <= 0 || factor == w.layoutScale {
		return
	}
	w.layoutScale = factor
	w.titleHeight = 0 // scaled for AppKit
	if w.parent != nil {
		w.sizeSettingsWindow()
		return
	}
	if w.frame != nil {
		w.frame.edge = C.int(factor.px(4))
	}
	C.SDL_SetWindowMinimumSize(w.handle, C.int(factor.px(540)), C.int(factor.px(300)))
}

func (w *window) scaleFor(percent int) (scale, bool) {
	return windowScale(C.GoString(C.SDL_GetCurrentVideoDriver()), float64(C.SDL_GetWindowDisplayScale(w.handle)), percent, w.displayArea())
}

func (w *window) autoScale() int {
	factor, _ := w.scaleFor(0)
	return factor.percent()
}

// Apply the Scale setting to the open window. Its size on screen stays.
func (w *window) setScale(percent int) {
	factor, follow := w.scaleFor(percent)
	w.followMonitor = follow
	w.applyScale(factor)
	w.updateCorners()
}

func (w *window) displayArea() box { return displayBounds(C.SDL_GetDisplayForWindow(w.handle)) }

func (w *window) updateRefreshRate() {
	if w.x11 == nil {
		return
	}
	interval := time.Second / 60
	mode := C.SDL_GetCurrentDisplayMode(C.SDL_GetDisplayForWindow(w.handle))
	if mode != nil && mode.refresh_rate > 0 {
		interval = time.Duration(float64(time.Second) / float64(mode.refresh_rate))
	}
	w.scrollClock = scrollClock{interval: interval}
}

func (w *window) rememberWindow(s *session) {
	if w.parent != nil {
		return
	}
	maximized, fullscreen, minimized := w.placement()
	if minimized || fullscreen || w.maximizeAfterFrame {
		return
	}
	s.Window.Maximized = maximized
	if maximized {
		return
	}
	var x, y C.int
	C.SDL_GetWindowSize(w.handle, &x, &y)
	if x > 0 && y > 0 {
		var left, top C.int
		C.SDL_GetWindowPosition(w.handle, &left, &top)
		s.Window = windowGeometry{X: int(left), Y: int(top), Width: float64(x) / float64(w.layoutScale), Height: float64(y) / float64(w.layoutScale)}
	}
}

func (w *window) size() (int, int) {
	var x, y, dw, dh C.int
	if w.windowsFrame.framebuffer != 0 {
		b := w.windowsFrame.bounds
		x, y, dw, dh = b.w, b.h, b.w, b.h
	} else {
		C.SDL_GetWindowSize(w.handle, &x, &y)
		C.SDL_GetWindowSizeInPixels(w.handle, &dw, &dh)
	}
	if w.pixelW > 0 && (w.pixelW != int(dw) || w.pixelH != int(dh)) {
		w.resizeUntil = time.Now().Add(120 * time.Millisecond)
	}
	if w.x11 != nil && !w.softwareGL && !w.resizeUntil.IsZero() {
		C.resizeFrameX11(w.x11, dw, dh)
	}
	w.pixelW, w.pixelH = int(dw), int(dh)
	if x > 0 && dw > 0 {
		w.pixelScale = w.layoutScale * (scale(dw) / scale(x))
	}
	return int(math.Ceil(float64(x) / float64(w.layoutScale))), int(math.Ceil(float64(y) / float64(w.layoutScale)))
}

// Position the input method at the painted caret. SDL takes window
// coordinates, which can differ from both layout and framebuffer pixels.
func (w *window) setTextArea(pixels box) {
	area := scale(w.layoutScale / w.pixelScale).rect(pixels)
	if area == w.textArea {
		return
	}
	w.textArea = area
	if area.h == 0 {
		C.SDL_SetTextInputArea(w.handle, nil, 0)
		return
	}
	rect := C.SDL_Rect{x: C.int(area.x), y: C.int(area.y), w: C.int(max(1, area.w)), h: C.int(area.h)}
	C.SDL_SetTextInputArea(w.handle, &rect, 0)
}

// Center in the parent and keep the entire dialog in the usable work area.
func settingsBounds(parent, area box, factor scale) box {
	w, h := min(factor.px(1024), area.w), min(factor.px(704), area.h)
	return box{
		clamp(parent.x+(parent.w-w)/2, area.x, area.x+area.w-w),
		clamp(parent.y+(parent.h-h)/2, area.y, area.y+area.h-h),
		w, h,
	}
}

func (w *window) settingsBounds() box {
	parent := w.handle
	var x, y, width, height C.int
	C.SDL_GetWindowPosition(parent, &x, &y)
	C.SDL_GetWindowSize(parent, &width, &height)
	return settingsBounds(box{int(x), int(y), int(width), int(height)}, w.displayArea(), w.layoutScale)
}

func (w *window) sizeSettingsWindow() {
	b := w.settingsBounds()
	C.SDL_SetWindowSize(w.handle, C.int(b.w), C.int(b.h))
	C.SDL_SetWindowPosition(w.handle, C.int(b.x), C.int(b.y))
}

// Keep the in-place settings view available on drivers which cannot make
// the same OpenGL context current on a second drawable.
func (w *window) openSettingsWindow() {
	if w == nil || w.handle == nil || w.parent != nil {
		return
	}
	b := w.settingsBounds()
	flags := C.SDL_WindowFlags(C.SDL_WINDOW_HIDDEN | C.SDL_WINDOW_OPENGL | C.SDL_WINDOW_HIGH_PIXEL_DENSITY)
	if w.style == customFrame {
		flags |= C.SDL_WINDOW_BORDERLESS
	}
	if w.alpha {
		flags |= C.SDL_WINDOW_TRANSPARENT
	}
	title := C.CString("Quack Settings")
	defer C.free(unsafe.Pointer(title))
	win := C.createDesktopWindow(title, C.SDL_Rect{x: C.int(b.x), y: C.int(b.y), w: C.int(b.w), h: C.int(b.h)}, flags)
	if win == nil {
		return
	}
	if w.x11 != nil {
		C.endResizeX11(w.x11)
	}
	if !C.SDL_SetWindowParent(win, w.handle) || !C.SDL_SetWindowModal(win, true) ||
		!C.SDL_GL_MakeCurrent(win, w.context) || !C.SDL_StartTextInput(win) || !C.SDL_ShowWindow(win) {
		fmt.Fprintln(os.Stderr, "quack: using inline settings:", sdlError())
		C.SDL_GL_MakeCurrent(w.handle, w.context)
		C.SDL_DestroyWindow(win)
		return
	}
	parent := w.windowSurface
	w.parent = &parent
	w.windowSurface = windowSurface{handle: win, touchpad: C.installTouchpad(win)}
	if w.style != systemFrame {
		w.frame = C.installFrame(win, 0)
	}
	if parent.wayland != nil {
		w.wayland = C.observeWayland(win, w.frame)
	}
	w.pixelW, w.pixelH = 0, 0
	w.updateCorners()
	C.SDL_RaiseWindow(win)
}

// Repaint the editor after a setting changes. No event pumping or input
// handling happens between the two context switches.
func (w *window) drawParent(draw func()) {
	if !C.SDL_GL_MakeCurrent(w.parent.handle, w.context) {
		return
	}
	child := w.windowSurface
	parent := w.parent
	w.windowSurface, w.parent = *parent, nil
	w.pixelW, w.pixelH = 0, 0
	draw()
	*parent = w.windowSurface
	w.windowSurface, w.parent = child, parent
	w.pixelW, w.pixelH = 0, 0
	C.SDL_GL_MakeCurrent(w.handle, w.context)
}

func (w *window) closeSettingsWindow() {
	if w == nil || w.parent == nil {
		return
	}
	child := w.windowSurface
	w.windowSurface, w.parent = *w.parent, nil
	C.SDL_GL_MakeCurrent(w.handle, w.context)
	C.removeWayland(child.wayland)
	C.removeTouchpad(child.touchpad)
	C.SDL_StopTextInput(child.handle)
	C.SDL_DestroyWindow(child.handle)
	C.free(unsafe.Pointer(child.frame))
	w.pixelW, w.pixelH = 0, 0
	if w.frame != nil {
		w.frame.edge = C.int(w.layoutScale.px(4))
	}
	C.SDL_SetWindowMinimumSize(w.handle, C.int(w.layoutScale.px(540)), C.int(w.layoutScale.px(300)))
	w.updateCorners()
}

func (w *window) close() {
	if w != nil {
		w.destroy()
	}
	C.SDL_Quit()
}

func (w *window) destroy() {
	w.closeSettingsWindow()
	w.sounds.close()
	C.removeWayland(w.wayland)
	C.removeTouchpad(w.touchpad)
	C.removeX11(w.x11)
	C.SDL_StopTextInput(w.handle)
	for _, c := range w.cursors {
		if c != nil {
			C.SDL_DestroyCursor(c)
		}
	}
	C.SDL_GL_DestroyContext(w.context)
	C.SDL_DestroyWindow(w.handle)
	C.free(unsafe.Pointer(w.frame))
}
func clipboard() string {
	s := C.SDL_GetClipboardText()
	defer C.SDL_free(unsafe.Pointer(s))
	return C.GoString(s)
}
func copyText(text string) bool {
	s := C.CString(text)
	defer C.free(unsafe.Pointer(s))
	return bool(C.SDL_SetClipboardText(s))
}
func sdlError() error { return errors.New(C.GoString(C.SDL_GetError())) }

var traceStart time.Time

func startup(label string) {
	if !traceStart.IsZero() {
		fmt.Fprintf(traceOut, "%s %s  ", label, time.Since(traceStart))
	}
}
func projectDisplay(saved windowGeometry, fallback C.SDL_DisplayID) C.SDL_DisplayID {
	if saved.valid() {
		point := C.SDL_Point{x: C.int(saved.X), y: C.int(saved.Y)}
		if id := C.SDL_GetDisplayForPoint(&point); id != 0 {
			return id
		}
	}
	if fallback == 0 {
		return C.SDL_GetPrimaryDisplay()
	}
	return fallback
}

func displayBounds(display C.SDL_DisplayID) box {
	var area C.SDL_Rect
	if !C.SDL_GetDisplayUsableBounds(display, &area) {
		C.SDL_GetDisplayBounds(display, &area)
	}
	return box{int(area.x), int(area.y), int(area.w), int(area.h)}
}

func (w *window) setTitle(title string) {
	handle := w.handle
	if w.parent != nil {
		handle = w.parent.handle
	}
	label := C.CString(title)
	C.SDL_SetWindowTitle(handle, label)
	C.free(unsafe.Pointer(label))
}

func (w *window) showProject(s *session) {
	if w.pondProgram != 0 {
		C.glDeleteProgram(w.pondProgram)
		buffer := w.pondBuffer
		C.glDeleteBuffers(1, &buffer)
		w.pondProgram = 0
	}
	w.setTitle(s.title())
	if maximized, fullscreen, _ := w.placement(); fullscreen || (maximized && s.Window.Maximized) {
		return
	}
	// Wayland reports a synthetic position. Size for the actual output
	// instead of choosing a monitor from another session's coordinates.
	display := C.SDL_GetDisplayForWindow(w.handle)
	if w.wayland == nil {
		display = projectDisplay(s.Window, display)
	}
	factor := w.layoutScale
	if w.followMonitor {
		if content := C.SDL_GetDisplayContentScale(display); content > 0 {
			factor = scale(content)
		}
	}
	w.restoreFrame(s.Window.bounds(factor, displayBounds(display)), factor)
	if s.Window.Maximized {
		// Commit the restored bounds before maximizing a staged native frame.
		if w.windowsFrame.framebuffer != 0 || w.macFramePending {
			w.maximizeAfterFrame = true
		} else {
			if C.SDL_MaximizeWindow(w.handle) && w.x11 != nil {
				// Keep the X11 resize counter held until the first project
				// frame is laid out at the window manager's final size.
				C.SDL_SyncWindow(w.handle)
			}
		}
	}
}

func (w *window) showWelcome() {
	// A mouse click can switch projects without giving the editor keyboard
	// focus. Request it before the smaller frame moves away from the pointer.
	if C.SDL_GetMouseFocus() == w.handle && C.SDL_GetKeyboardFocus() != w.handle {
		w.raise()
	}
	w.pointer(cursorArrow)
	w.setTitle(appName)
	w.initWelcome()
	// Keep welcome maximized until a project supplies its own placement.
	if maximized, fullscreen, _ := w.placement(); maximized && !fullscreen {
		return
	}
	// Restoring a fullscreen editor can move it to another display.
	display := projectDisplay(windowGeometry{}, C.SDL_GetDisplayForWindow(w.handle))
	w.restoreFrame(welcomeBounds(w.layoutScale, displayBounds(display)), w.layoutScale)
}

func (w *window) restoreFrame(frame box, factor scale) {
	b := C.SDL_Rect{x: C.int(frame.x), y: C.int(frame.y), w: C.int(frame.w), h: C.int(frame.h)}
	if runtime.GOOS == "windows" && w.style == customFrame {
		if C.stageWindowsFrame(&w.windowsFrame, b) {
			w.previousScale, w.layoutScale = w.layoutScale, factor
			return
		}
		C.restoreWindowsFrame(w.handle, b)
	} else {
		w.restoreSDLFrame(b)
	}
	w.frameRestored()
}

func (w *window) frameRestored() {
	if w.followMonitor {
		w.updateDPI()
	}
	w.updateCorners()
}

func (w *window) restoreSDLFrame(b C.SDL_Rect) {
	if C.SDL_GetWindowFlags(w.handle)&C.SDL_WINDOW_FULLSCREEN != 0 {
		C.SDL_SetWindowFullscreen(w.handle, false)
		C.SDL_SyncWindow(w.handle)
	}
	if w.style == macFrame && C.beginMacProjectFrame(w.handle, b) {
		w.macFramePending = true
		w.titleHeight = 0
		return
	}
	if w.maximized() {
		C.SDL_RestoreWindow(w.handle)
		C.SDL_SyncWindow(w.handle)
	}
	if w.wayland != nil {
		// SDL stages the surface geometry with the next buffer. Leave placement
		// to the compositor and present before pumping more configure events.
		C.SDL_SetWindowSize(w.handle, b.w, b.h)
		return
	}
	C.beginProjectX11(w.x11)
	if w.frame != nil {
		C.prepareCornerResize(w.handle, &w.frame.corners, b.w, b.h)
	}
	C.restoreProjectFrame(w.handle, b)
}

func (p *painter) newWindow(title string, saved windowGeometry, percent int, maximized, fullscreen, welcome bool, video chan<- bool) (*window, error) {
	initialized := bool(C.initVideo())
	video <- initialized
	if !initialized {
		return nil, sdlError()
	}
	if runtime.GOOS == "darwin" {
		version := C.CString(appVersion)
		C.installMacMenu(version, evSettings)
		C.free(unsafe.Pointer(version))
	}
	startup("SDL")
	display := projectDisplay(saved, 0)
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_MAJOR_VERSION, 3)
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_MINOR_VERSION, 3)
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_PROFILE_MASK, C.SDL_GL_CONTEXT_PROFILE_CORE)
	C.SDL_GL_SetAttribute(C.SDL_GL_DOUBLEBUFFER, 1)
	// All layers draw in order. Avoid allocating a depth buffer at every resize.
	C.SDL_GL_SetAttribute(C.SDL_GL_DEPTH_SIZE, 0)
	driver := C.GoString(C.SDL_GetCurrentVideoDriver())
	area := displayBounds(display)
	factor, followMonitor := windowScale(driver, float64(C.SDL_GetDisplayContentScale(display)), percent, area)
	var frame box
	if welcome {
		frame = welcomeBounds(factor, area)
	} else {
		frame = saved.bounds(factor, area)
	}
	width, height := frame.w, frame.h
	// On X11 the drawable and window have the same pixel scale. Prepare
	// both icons while GLX loads. Compact welcome layouts check size again.
	var icons <-chan *image.NRGBA
	if driver == "x11" {
		// The bundled SDL can skip its temporary GLES capability context.
		// Distribution SDL ignores this private hint.
		C.desktopGLOnly()
		icons = p.prepareIcons(factor, welcome)
	}
	flags := C.SDL_WindowFlags(C.SDL_WINDOW_OPENGL | C.SDL_WINDOW_RESIZABLE | C.SDL_WINDOW_HIGH_PIXEL_DENSITY | C.SDL_WINDOW_BORDERLESS)
	if driver == "x11" {
		// Advertise synchronized resizing before the window manager maps us.
		flags |= C.SDL_WINDOW_HIDDEN
	} else if driver == "cocoa" {
		// AppKit owns the traffic lights, rounded frame and fullscreen behavior.
		flags &^= C.SDL_WINDOW_BORDERLESS
		flags |= C.SDL_WINDOW_HIDDEN
	}
	// On X11, create the borderless frame before entering fullscreen so
	// the window manager keeps it undecorated when returning to welcome.
	if fullscreen && driver != "x11" {
		flags |= C.SDL_WINDOW_FULLSCREEN
	} else if (maximized || (!welcome && saved.Maximized)) && !fullscreen {
		flags |= C.SDL_WINDOW_MAXIMIZED
	}
	label := C.CString(title)
	defer C.free(unsafe.Pointer(label))
	startup("DPI")
	bounds := C.SDL_Rect{x: C.int(frame.x), y: C.int(frame.y), w: C.int(width), h: C.int(height)}
	var ctx C.SDL_GLContext
	var win *C.SDL_Window
	if driver == "wayland" || driver == "x11" {
		win = C.alphaWindow(label, bounds, flags, &ctx, C._Bool(driver == "x11"))
	}
	alpha := win != nil
	if win == nil {
		win = C.createDesktopWindow(label, bounds, flags)
		if win == nil {
			return nil, sdlError()
		}
	}
	if driver == "cocoa" {
		C.layoutMacTitleBar(win, C.int(factor.px(bar)))
	}
	// On Cocoa, SDL_SetWindowIcon replaces the application's Dock icon.
	if driver != "cocoa" || C.hasMacBundleIcon() == 0 {
		var img *image.NRGBA
		if icons != nil {
			img = <-icons
		} else {
			img = appIcon(128)
		}
		C.setIcon(win, C.int(img.Rect.Dx()), unsafe.Pointer(&img.Pix[0]))
	}
	C.SDL_SetWindowMinimumSize(win, C.int(min(width, factor.px(540))), C.int(min(height, factor.px(300))))
	startup("window")
	if ctx == nil {
		ctx = C.SDL_GL_CreateContext(win)
		if ctx == nil {
			err := sdlError()
			C.SDL_DestroyWindow(win)
			return nil, err
		}
	}
	if missing := C.quackLoadOpenGL(); missing != nil {
		C.SDL_GL_DestroyContext(ctx)
		C.SDL_DestroyWindow(win)
		return nil, fmt.Errorf("OpenGL 3.3 required: missing %s", C.GoString(missing))
	}
	startup("context")
	w := &window{windowSurface: windowSurface{handle: win}, context: ctx, layoutScale: factor, pixelScale: factor, followMonitor: followMonitor, alpha: alpha}
	w.frame = C.installFrame(win, C.int(factor.px(4)))
	if driver == "cocoa" {
		w.style = macFrame
	} else if w.frame != nil {
		w.style = customFrame
	}
	w.touchpad = C.installTouchpad(win)
	if driver == "windows" {
		w.traceScroll = !traceStart.IsZero()
		w.touchpadSource = C.GoString(C.touchpadSource(w.touchpad))
		startup(w.touchpadSource)
	}
	w.x11 = C.installX11(win)
	if driver == "wayland" {
		w.wayland = C.observeWayland(win, w.frame)
	}
	w.updateCorners()
	if fullscreen && driver == "x11" {
		C.SDL_SetWindowFullscreen(win, true)
	}
	if w.x11 != nil {
		C.beginShowX11(w.x11)
	} else if flags&C.SDL_WINDOW_HIDDEN != 0 && !C.SDL_ShowWindow(win) {
		err := sdlError()
		w.destroy()
		return nil, err
	}
	// Enable text input before SDL pumps the first X11 focus and key events.
	if !C.SDL_StartTextInput(win) {
		err := sdlError()
		w.destroy()
		return nil, err
	}
	startup("input")
	if err := w.initGL(); err != nil {
		w.destroy()
		return nil, err
	}
	if welcome {
		w.initWelcome()
	}
	startup("shaders")
	if w.x11 != nil && !C.SDL_ShowWindow(win) {
		err := sdlError()
		w.destroy()
		return nil, err
	}
	if !traceStart.IsZero() && w.x11 != nil && w.x11.opcode != 0 {
		startup("XI2")
	}
	w.renderer = C.GoString((*C.char)(unsafe.Pointer(C.glGetString(C.GL_RENDERER))))
	renderer := strings.ToLower(w.renderer)
	w.softwareGL = strings.Contains(renderer, "llvmpipe") || strings.Contains(renderer, "softpipe") || strings.Contains(renderer, "swiftshader")
	if w.softwareGL {
		fmt.Fprintln(os.Stderr, "quack: software OpenGL driver:", w.renderer)
	}
	C.SDL_GL_SetSwapInterval(1)
	w.updateRefreshRate()
	return w, nil
}

func (w *window) initWelcome() {
	if id := C.x11WindowID(w.handle); id != 0 {
		w.portalParent = fmt.Sprintf("x11:%x", id)
	} else if handle := C.waylandExport(w.handle); handle != nil {
		w.portalParent = "wayland:" + C.GoString(handle)
	}
	// A driver that can't draw the illustration can still open projects.
	pond, err := linkProgram(pondVertex, pondFragment)
	if err != nil {
		fmt.Fprintln(os.Stderr, "quack: welcome illustration:", err)
	} else {
		w.pondProgram = pond
		var vbo C.GLuint
		C.glGenBuffers(1, &vbo)
		w.pondBuffer = vbo
		s := C.CString("screen")
		w.pondScreen = C.glGetUniformLocation(w.pondProgram, s)
		C.free(unsafe.Pointer(s))
	}
}

const shaderVersion = "#version 330 core\n"

const vertexShader = `layout(location=0) in vec4 rect;
layout(location=1) in vec2 origin;
layout(location=2) in uint tint;
uniform vec4 screen; // size in pixels and origin in clip coordinates
uniform float caretFade;
#ifdef WEB
uniform vec4 webThumb[4];
flat out vec2 thumbShape;
#endif
out vec2 uv;
flat out vec4 ink;
flat out int kind;
void main(){
 vec2 size=rect.zw;
 bool map=origin.x==-2.;
 // When scrolling past the end, rect.w spans the line starts. Include
 // the last stroke even if a whole line is less than half a pixel high.
 if(map && origin.y<0.) size.y+=float(tint>>24u);
 vec2 d=vec2(gl_VertexID & 1,gl_VertexID >> 1)*size;
 gl_Position=vec4((rect.xy+d)/screen.xy*vec2(2,-2)+screen.zw,0,1);
 uv=(origin+d)/1024.;
 kind=origin.x<0. ? 1 : (origin.x>=1024. ? 2 : 0);
 ink=vec4((tint>>16u)&255u,(tint>>8u)&255u,tint&255u,255u-(tint>>24u))/255.;
 if(origin.x==-3.) ink.a*=1.-caretFade;
#ifdef WEB
 thumbShape=vec2(0.);
 if(origin.x<=-6. && origin.x>=-9.){
  int i=int(-origin.x)-6;
  vec4 bar=webThumb[i];
  vec2 sz=vec2(origin.y,bar.z);
  vec2 offset=vec2(gl_VertexID & 1,gl_VertexID >> 1)*sz;
  vec2 pos=bar.xy+offset;
  if((i & 1)!=0) pos=pos.yx;
  gl_Position=vec4((rect.xy+pos)/screen.xy*vec2(2,-2)+screen.zw,0,1);
  uv=offset-0.5*sz;
  thumbShape=vec2(0.5*sz.x,0.5*(sz.y-sz.x));
  ink.a*=bar.w;
  kind=8;
  return;
 }
 if(origin.x==-4. || origin.x==-5.){
  kind=int(-origin.x);
  uv=d;
  // Only oversized panes request a lower-resolution surface.
  if(tint!=0u){kind+=2;uv=d/size*vec2(tint>>16u,tint&65535u);}
 }
#endif
 if(map){
  kind=3;
  float rows=abs(origin.y);
  float stepY=rect.w/(origin.y<0. ? rows-1. : rows);
  // Leave one eighth of each row clear, with a cap for short files.
  float stroke=min(float(tint>>24u),stepY*(3./4.));
  float left=float((tint>>8u)&65535u);
  uv=vec2(left+d.x/size.x*float(tint&255u),d.y);
  ink=vec4(stroke,stepY,1./stepY,rows);
 }
}`
const fragmentShader = `in vec2 uv;
flat in vec4 ink;
flat in int kind;
uniform sampler2D atlas;
uniform sampler2D overview;
#ifdef WEB
flat in vec2 thumbShape;
uniform sampler2D webTab, webSide;
#endif
out vec4 color;
vec4 mapStroke(int row,float y){
 float top=float(row)*ink.y-y;
 float coverage=max(0.,min(1.,top+ink.x)-max(0.,top));
 vec4 c=texelFetch(overview,ivec2(int(uv.x),row),0);
 c.a*=coverage;
 return c;
}
vec4 mapPixel(){
 // Find the strokes whose ends and starts overlap the pixel [y, y+1).
 float y=floor(uv.y);
 int first=max(0,int(floor((y-ink.x)*ink.z))+1);
 int last=int(min(ink.w,ceil((y+1.)*ink.z)))-1;
 vec4 c=mapStroke(last,y);
 if(first>=last) return c;
 // Blend shared pixels in premultiplied color so gaps stay transparent.
 vec4 sum=vec4(c.rgb*c.a,c.a);
 for(int row=first;row<last;row++){
  c=mapStroke(row,y);
  sum+=vec4(c.rgb*c.a,c.a);
 }
 if(sum.a>0.) sum.rgb/=sum.a;
 return sum;
}
void main(){
 if(kind==3){
  color=mapPixel();
  // Lift faint strokes after filtering, keeping gaps clear and full ink
  // at the original 204/255 opacity from paintLine.
  color.a+=0.5*color.a*(0.8-color.a);
#ifdef WEB
 }else if(kind==4){
  // Clip shrinking panes and extend only the exposed edge while growing.
  color=texelFetch(webTab,min(ivec2(uv),textureSize(webTab,0)-1),0);
 }else if(kind==5){
  color=texelFetch(webSide,min(ivec2(uv),textureSize(webSide,0)-1),0);
 }else if(kind==6){
  color=texture(webTab,uv/vec2(textureSize(webTab,0)));
 }else if(kind==8){
  color=ink;
  float dist=length(vec2(uv.x,max(abs(uv.y)-thumbShape.y,0.)));
  color.a*=clamp(thumbShape.x+0.5-dist,0.,1.);
 }else if(kind==7){
  color=texture(webSide,uv/vec2(textureSize(webSide,0)));
#endif
 }else if(kind==2){
  ivec2 p=ivec2(uv*1024.);
  p.x=(p.x-1024)*4;
  color=vec4(texelFetch(atlas,p,0).r,texelFetch(atlas,p+ivec2(1,0),0).r,
             texelFetch(atlas,p+ivec2(2,0),0).r,texelFetch(atlas,p+ivec2(3,0),0).r);
  color.a*=ink.a;
 }else{
  color=vec4(ink.rgb,ink.a*(kind==1 ? 1. : texture(atlas,uv).r));
 }
}`

func linkProgram(vertex, fragment string) (C.GLuint, error) {
	p := C.glCreateProgram()
	for _, stage := range [...]struct {
		typ C.GLenum
		src string
	}{{C.GL_VERTEX_SHADER, vertex}, {C.GL_FRAGMENT_SHADER, fragment}} {
		s := C.glCreateShader(stage.typ)
		str := C.CString(stage.src)
		C.sources(s, str)
		C.free(unsafe.Pointer(str))
		C.glCompileShader(s)
		var ok C.GLint
		C.glGetShaderiv(s, C.GL_COMPILE_STATUS, &ok)
		if ok == 0 {
			var log [2048]C.char
			C.glGetShaderInfoLog(s, 2048, nil, &log[0])
			C.glDeleteShader(s)
			C.glDeleteProgram(p)
			return 0, errors.New(C.GoString(&log[0]))
		}
		C.glAttachShader(p, s)
		C.glDeleteShader(s)
	}
	C.glLinkProgram(p)
	var ok C.GLint
	C.glGetProgramiv(p, C.GL_LINK_STATUS, &ok)
	if ok == 0 {
		C.glDeleteProgram(p)
		return 0, errors.New("OpenGL shader link failed")
	}
	return p, nil
}

// Keep the editor in one batch. Only a window that receives a browser
// frame needs the extra samplers, scaling modes and scrollbar geometry.
func (w *window) editorProgram(web bool) error {
	header := shaderVersion
	if web {
		header += "#define WEB\n"
	}
	p, err := linkProgram(header+vertexShader, header+fragmentShader)
	if err != nil {
		return err
	}
	C.glUseProgram(p)
	if w.program != 0 {
		C.glDeleteProgram(w.program)
		w.compiler = compilerIdle{}
	}
	w.program, w.webProgram = p, web
	w.lastFade = 0
	s := C.CString("screen")
	w.screen = C.glGetUniformLocation(p, s)
	C.free(unsafe.Pointer(s))
	s = C.CString("caretFade")
	w.caretFade = C.glGetUniformLocation(p, s)
	C.free(unsafe.Pointer(s))
	s = C.CString("overview")
	C.glUniform1i(C.glGetUniformLocation(p, s), 1)
	C.free(unsafe.Pointer(s))
	if web {
		for i := range w.webThumbLoc {
			s = C.CString(fmt.Sprintf("webThumb[%d]", i))
			w.webThumbLoc[i] = C.glGetUniformLocation(p, s)
			C.free(unsafe.Pointer(s))
		}
		for i, name := range []string{"webTab", "webSide"} {
			s = C.CString(name)
			C.glUniform1i(C.glGetUniformLocation(p, s), C.GLint(2+i))
			C.free(unsafe.Pointer(s))
		}
	}
	return nil
}

func (w *window) initGL() error {
	if err := w.editorProgram(false); err != nil {
		return err
	}
	var vao, vbo, tex C.GLuint
	C.glGenVertexArrays(1, &vao)
	C.glBindVertexArray(vao)
	C.glGenBuffers(1, &vbo)
	w.buffer = vbo
	C.glBindBuffer(C.GL_ARRAY_BUFFER, vbo)
	C.initAttributes()
	C.glGenTextures(1, &tex)
	C.glBindTexture(C.GL_TEXTURE_2D, tex)
	C.glTexImage2D(C.GL_TEXTURE_2D, 0, C.GL_R8, 1024, 1024, 0, C.GL_RED, C.GL_UNSIGNED_BYTE, nil)
	C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MIN_FILTER, C.GL_NEAREST)
	C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MAG_FILTER, C.GL_NEAREST)
	C.glPixelStorei(C.GL_UNPACK_ALIGNMENT, 1)
	C.glEnable(C.GL_BLEND)
	if w.alpha || w.style == macFrame {
		C.surfaceBlend()
	} else {
		C.glBlendFunc(C.GL_SRC_ALPHA, C.GL_ONE_MINUS_SRC_ALPHA)
	}
	return nil
}

func (w *window) drawPond(water ink, shapes []pondShape) {
	C.glViewport(0, 0, C.int(w.pixelW), C.int(w.pixelH))
	C.glClearColor(C.float(water>>16&255)/255, C.float(water>>8&255)/255, C.float(water&255)/255, 1)
	C.glClear(C.GL_COLOR_BUFFER_BIT)
	C.glUseProgram(w.pondProgram)
	C.glUniform2f(w.pondScreen, C.float(w.pixelW), C.float(w.pixelH))
	C.glBindBuffer(C.GL_ARRAY_BUFFER, w.pondBuffer)
	C.pondAttributes()
	C.glBufferData(C.GL_ARRAY_BUFFER, C.GLsizeiptr(uintptr(len(shapes))*unsafe.Sizeof(shapes[0])), unsafe.Pointer(&shapes[0]), C.GL_STREAM_DRAW)
	C.glDrawArraysInstanced(C.GL_TRIANGLE_STRIP, 0, 4, C.GLsizei(len(shapes)))
	C.glBindBuffer(C.GL_ARRAY_BUFFER, w.buffer)
	C.attributes(0)
	C.glUseProgram(w.program)
}

func (w *window) restoreEditorBatch() {
	C.glBindBuffer(C.GL_ARRAY_BUFFER, w.buffer)
	C.initAttributes()
	C.glUseProgram(w.program)
}

func upload(x, y, w, h int, pix []byte) {
	C.glTexSubImage2D(C.GL_TEXTURE_2D, 0, C.int(x), C.int(y), C.int(w), C.int(h), C.GL_RED, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&pix[0]))
}

// Store the visible overviews side by side on unit one. Each is still
// a single quad in the editor batch, with independent partial uploads.
func (w *window) uploadMap(slot, slots, first int, pixels []byte) {
	C.glActiveTexture(C.GL_TEXTURE1)
	if w.mapSlots == 0 {
		var tex C.GLuint
		C.glGenTextures(1, &tex)
		C.glBindTexture(C.GL_TEXTURE_2D, tex)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MIN_FILTER, C.GL_NEAREST)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MAG_FILTER, C.GL_NEAREST)
	}
	if w.mapSlots != slots {
		C.glTexImage2D(C.GL_TEXTURE_2D, 0, C.GL_RGBA8, C.int(slots*mapCols), mapRows, 0, C.GL_RGBA, C.GL_UNSIGNED_BYTE, nil)
		w.mapSlots = slots
	}
	C.glTexSubImage2D(C.GL_TEXTURE_2D, 0, C.int(slot*mapCols), C.int(first), mapCols, C.int(len(pixels)/mapStride), C.GL_RGBA, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&pixels[0]))
	C.glActiveTexture(C.GL_TEXTURE0)
}
func (w *window) batch(q []quad, fade float32, mask bool, zoom batchZoom) {
	if len(q) == 0 {
		return
	}
	C.glViewport(0, 0, C.int(w.pixelW), C.int(w.pixelH))
	width, height := float64(w.pixelW), float64(w.pixelH)
	x, y := -1.0, 1.0
	if zoom.sx != 0 {
		x += 2 * zoom.x * (1 - zoom.sx) / width
		y -= 2 * zoom.y * (1 - zoom.sy) / height
		width, height = width/zoom.sx, height/zoom.sy
		// Interpolate glyph masks only while drawing at a non-native scale.
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MIN_FILTER, C.GL_LINEAR)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MAG_FILTER, C.GL_LINEAR)
		defer C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MIN_FILTER, C.GL_NEAREST)
		defer C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MAG_FILTER, C.GL_NEAREST)
	}
	C.glUniform4f(w.screen, C.float(width), C.float(height), C.float(x), C.float(y))
	C.glBufferData(C.GL_ARRAY_BUFFER, C.GLsizeiptr(uintptr(len(q))*unsafe.Sizeof(q[0])), unsafe.Pointer(&q[0]), C.GL_STREAM_DRAW)
	w.batchCount = C.GLsizei(len(q))
	w.batchMask = mask
	if mask {
		w.batchCount -= 4
	}
	w.drawBatch(fade)
}
func (w *window) drawBatch(fade float32) {
	if w.lastFade != fade {
		C.glUniform1f(w.caretFade, C.float(fade))
		w.lastFade = fade
	}
	C.glDrawArraysInstanced(C.GL_TRIANGLE_STRIP, 0, 4, w.batchCount)
	if w.batchMask {
		C.maskCorners(w.batchCount)
	}
}
func (w *window) present() {
	if w.maximizeAfterFrame {
		defer func() {
			w.maximizeAfterFrame = false
			C.SDL_MaximizeWindow(w.handle)
		}()
	}
	if w.windowsFrame.framebuffer != 0 {
		C.finishWindowsFrame(w.handle, &w.windowsFrame)
		w.layoutScale = w.previousScale
		w.frameRestored()
		return
	}
	if w.x11 != nil {
		C.swapX11(w.x11, w.handle)
		return
	}
	C.swapWindow(w.handle, C.int(w.pixelW), C.int(w.pixelH))
	if w.macFramePending {
		C.endMacProjectFrame()
		w.macFramePending = false
	}
}

// A hidden tab keeps its last texture. Texture units follow the visible
// slots, independently of the shared buffers leased by the helper.
func (p *webPane) bindTexture(slot int) {
	C.glActiveTexture(C.GL_TEXTURE0 + C.GLenum(2+slot))
	C.glBindTexture(C.GL_TEXTURE_2D, C.GLuint(p.texture))
	C.glActiveTexture(C.GL_TEXTURE0)
}

// Finish uploading before returning the shared RGBA frame to Ombrine.
func (p *webPane) upload(slot, w, h int, pixels []byte) {
	C.glActiveTexture(C.GL_TEXTURE0 + C.GLenum(2+slot))
	defer C.glActiveTexture(C.GL_TEXTURE0)
	if p.texture != 0 {
		C.glBindTexture(C.GL_TEXTURE_2D, C.GLuint(p.texture))
	} else {
		var t C.GLuint
		C.glGenTextures(1, &t)
		p.texture = uint32(t)
		C.glBindTexture(C.GL_TEXTURE_2D, t)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MIN_FILTER, C.GL_LINEAR)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MAG_FILTER, C.GL_LINEAR)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_WRAP_S, C.GL_CLAMP_TO_EDGE)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_WRAP_T, C.GL_CLAMP_TO_EDGE)
	}
	ptr := unsafe.Pointer(&pixels[0])
	if p.texW != w || p.texH != h {
		C.glTexImage2D(C.GL_TEXTURE_2D, 0, C.GL_RGBA8, C.int(w), C.int(h), 0, C.GL_RGBA, C.GL_UNSIGNED_BYTE, ptr)
		p.texW, p.texH = w, h
	} else {
		C.glTexSubImage2D(C.GL_TEXTURE_2D, 0, 0, 0, C.int(w), C.int(h), C.GL_RGBA, C.GL_UNSIGNED_BYTE, ptr)
	}
}

func (p *webPane) release() {
	if p.texture != 0 {
		t := C.GLuint(p.texture)
		C.glDeleteTextures(1, &t)
		p.texture, p.texW, p.texH = 0, 0, 0
	}
}

func (w *window) webThumbs(slot int, p *webPane, thickness int) {
	if w == nil || !w.webProgram {
		return
	}
	for axis := range 2 {
		i := slot*2 + axis
		bar := p.thumb(axis, thickness)
		if w.lastWebThumb[i] != bar {
			C.glUniform4f(w.webThumbLoc[i], C.float(bar[0]), C.float(bar[1]), C.float(bar[2]), C.float(bar[3]))
			w.lastWebThumb[i] = bar
		}
	}
}
