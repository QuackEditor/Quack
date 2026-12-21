package main

/*
#cgo pkg-config: sdl2
#cgo linux freebsd netbsd openbsd pkg-config: gl xext
#cgo freebsd netbsd openbsd pkg-config: x11
#cgo linux pkg-config: xi wayland-client
#cgo darwin LDFLAGS: -framework OpenGL -framework AppKit
#cgo windows LDFLAGS: -lopengl32 -lcomctl32 -ldwmapi -lninput
#define SDL_MAIN_HANDLED
#define GL_GLEXT_PROTOTYPES 1
#define SDL_DISABLE_IMMINTRIN_H
#define SDL_DISABLE_MMINTRIN_H
#define SDL_DISABLE_XMMINTRIN_H
#define SDL_DISABLE_EMMINTRIN_H
#include <SDL.h>
#ifdef __APPLE__
#define GL_SILENCE_DEPRECATION
#include <OpenGL/gl3.h>
int hasMacBundleIcon(void);
void layoutMacTitleBar(SDL_Window *win, int height);
#define QUACK_CONTROL (KMOD_CTRL | KMOD_GUI)
#else
#include <SDL_opengl.h>
static int hasMacBundleIcon(void) { return 0; }
static void layoutMacTitleBar(SDL_Window *win, int height) {}
#define QUACK_CONTROL KMOD_CTRL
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
static void trimCompilerHeap(void) {
#ifdef __GLIBC__
 malloc_trim(0);
#endif
}

static void allowForeground(int pid) {
#ifdef _WIN32
 AllowSetForegroundWindow(pid);
#endif
}

static int postRaise(uintptr_t file) {
 SDL_Event e = { .type = SDL_USEREVENT };
 e.user.data1 = (void *)file;
 return SDL_PushEvent(&e);
}

static void postWake(void) {
 SDL_Event e = { .type = SDL_USEREVENT + 1 };
 SDL_PushEvent(&e);
}

static int initVideo(void) {
 SDL_SetMainReady();
#if !defined(_WIN32) && !defined(__APPLE__)
 // Match quack.desktop even when SDL cannot infer the executable name.
 SDL_setenv("SDL_VIDEO_X11_WMCLASS", "quack", 0);
 SDL_setenv("SDL_VIDEO_WAYLAND_WMCLASS", "quack", 0);
 SDL_SetHint("SDL_APP_ID", "quack"); // sdl2-compat
#endif
#ifdef _WIN32
 // sdl2-compat defaults to DPI-unaware. Keep SDL coordinates in physical
 // pixels and let Quack scale the layout and rasterize fonts exactly once.
 SDL_SetHintWithPriority("SDL_WINDOWS_DPI_AWARENESS", "permonitorv2", SDL_HINT_OVERRIDE);
 SDL_SetHintWithPriority("SDL_WINDOWS_DPI_SCALING", "0", SDL_HINT_OVERRIDE);
#endif
 return SDL_Init(SDL_INIT_VIDEO);
}

// SDL keeps this callback and its data for the lifetime of the window.
// Coordinates here are SDL window units, independent of the GL drawable.
typedef struct { SDL_Rect drag, side, arrow; int edge; Corners corners; } Frame;
static SDL_HitTestResult SDLCALL frameHit(SDL_Window *win, const SDL_Point *p, void *data) {
 const Frame *f = data;
 Uint32 flags = SDL_GetWindowFlags(win);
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
 return SDL_PointInRect(p, &f->drag) || SDL_PointInRect(p, &f->side)
     ? SDL_HITTEST_DRAGGABLE : SDL_HITTEST_NORMAL;
}
static Frame *installFrame(SDL_Window *win, int edge) {
 Frame *f = calloc(1,sizeof(Frame));
 if (f) {
  f->edge = edge;
  if (SDL_SetWindowHitTest(win,frameHit,f) == 0) return f;
  free(f);
 }
 // Keep system controls on drivers without native move/resize support.
 SDL_SetWindowBordered(win,SDL_TRUE);
 return NULL;
}

#include "window_wayland.h"

// SDL_Event is a C union. Convert only events used by the desktop adapter.
typedef struct {int kind,x,y,button,clicks,mod,continuous; SDL_HitTestResult hit; Uint32 wheelTime; float scrollX, scrollY; char text[64]; uintptr_t file;} Input;
enum { QUACK_PAN_PIXELS = 2 };
static int pollInput(Input *r, int timeout, SDL_Window *win, Frame *frame, QuackTouchpad *pad) {
#ifdef _WIN32
 if(pad && readTouchpad(pad,&timeout,&r->x,&r->y,&r->scrollX,&r->scrollY)){
  r->kind=SDL_MOUSEWHEEL; r->wheelTime=SDL_GetTicks(); r->continuous=QUACK_PAN_PIXELS; r->mod=SDL_GetModState();
  return 1;
 }
#endif
 SDL_Event e;
 if(!SDL_WaitEventTimeout(&e,timeout))return 0;
 if(e.type == SDL_USEREVENT + 1)return -1;
 r->kind=e.type;
 r->mod=SDL_GetModState();
 switch(e.type){
 case SDL_USEREVENT:r->file=(uintptr_t)e.user.data1;break;
 case SDL_WINDOWEVENT:r->button=e.window.event;break;
 case SDL_KEYDOWN:
  SDL_strlcpy(r->text,SDL_GetKeyName(e.key.keysym.sym),64);r->mod=e.key.keysym.mod;break;
 case SDL_TEXTINPUT:SDL_strlcpy(r->text,e.text.text,64);break;
 case SDL_MOUSEBUTTONDOWN:case SDL_MOUSEBUTTONUP:
  r->x=e.button.x;r->y=e.button.y;r->clicks=e.button.clicks;r->button=e.button.button;break;
 case SDL_MOUSEMOTION:r->x=e.motion.x;r->y=e.motion.y;break;
 case SDL_MOUSEWHEEL:
  r->wheelTime=e.wheel.timestamp;
  r->continuous=e.wheel.which==QUACK_XI_SCROLL;
  r->scrollX=e.wheel.preciseX;r->scrollY=e.wheel.preciseY;
  if(e.wheel.direction==SDL_MOUSEWHEEL_FLIPPED){r->scrollX*=-1;r->scrollY*=-1;}
#if SDL_VERSION_ATLEAST(2,26,0)
  r->x=e.wheel.mouseX;r->y=e.wheel.mouseY;
#else
  SDL_GetMouseState(&r->x,&r->y);
#endif
  break;
 }
 if(e.type==SDL_MOUSEMOTION || e.type==SDL_MOUSEBUTTONUP){
  SDL_Point p = { r->x, r->y };
  r->hit = frame ? frameHit(win,&p,frame) : SDL_HITTEST_NORMAL;
 }
 return 1;
}
static void sources(GLuint shader,const char *src){glShaderSource(shader,1,&src,NULL);}
static void setIcon(SDL_Window *win, int size, const void *pixels) {
 SDL_Surface *icon = SDL_CreateRGBSurfaceWithFormat(0, size, size, 32, SDL_PIXELFORMAT_RGBA32);
 if (!icon) return;
 SDL_memcpy(icon->pixels, pixels, size*size*4);
 SDL_SetWindowIcon(win, icon);
 SDL_FreeSurface(icon);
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
#if defined(SDL_VIDEO_DRIVER_WAYLAND) || defined(SDL_VIDEO_DRIVER_X11)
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
	"math"
	"os"
	"runtime/cgo"
	"strings"
	"time"
	"unsafe"
)

type window struct {
	handle                  *C.SDL_Window
	frame                   *C.Frame
	style                   frameStyle
	titleHeight             int
	touchpad                *C.QuackTouchpad
	touchpadSource          string
	lastScroll              string
	scrollDX, scrollDY      float64
	traceScroll             bool
	scrollClock             scrollClock
	compiler                compilerIdle
	x11                     *C.QuackX11
	wayland                 *C.QuackWayland
	portalParent            string
	context                 C.SDL_GLContext
	program, pondProgram    C.GLuint
	buffer, pondBuffer      C.GLuint
	pondScreen              C.GLint
	screen, caretFade       C.GLint
	lastFade                float32
	batchCount              C.GLsizei
	alpha, batchMask        bool
	mapTexture              bool
	cursors                 [cursorCount]*C.SDL_Cursor
	cursor                  int
	input                   C.Input
	renderer                string
	softwareGL              bool
	layoutScale, pixelScale scale
	followMonitor           bool
	pixelW, pixelH          int
}

const (
	evRaise       = C.SDL_USEREVENT
	evQuit        = C.SDL_QUIT
	evWindow      = C.SDL_WINDOWEVENT
	evKey         = C.SDL_KEYDOWN
	evText        = C.SDL_TEXTINPUT
	evMouse       = C.SDL_MOUSEMOTION
	evDown        = C.SDL_MOUSEBUTTONDOWN
	evUp          = C.SDL_MOUSEBUTTONUP
	evWheel       = C.SDL_MOUSEWHEEL
	focusGained   = C.SDL_WINDOWEVENT_FOCUS_GAINED
	focusLost     = C.SDL_WINDOWEVENT_FOCUS_LOST
	mouseEnter    = C.SDL_WINDOWEVENT_ENTER
	mouseLeave    = C.SDL_WINDOWEVENT_LEAVE
	windowHitTest = C.SDL_WINDOWEVENT_HIT_TEST
	windowClose   = C.SDL_WINDOWEVENT_CLOSE
	windowResized = C.SDL_WINDOWEVENT_SIZE_CHANGED
	windowMoved   = C.SDL_WINDOWEVENT_MOVED
	windowHidden  = C.SDL_WINDOWEVENT_HIDDEN
	windowShown   = C.SDL_WINDOWEVENT_SHOWN
	windowMini    = C.SDL_WINDOWEVENT_MINIMIZED
	windowRestore = C.SDL_WINDOWEVENT_RESTORED
)

type event struct {
	kind, x, y, button, clicks       int
	resizeCursor                     int
	ctrl, shift, alt, command, altGr bool
	continuous                       bool
	wheelTime                        uint32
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

// A new GL context compiles all of its programs before the first event
// wait. Give input priority and only reclaim the compiler once, after
// a quiet period and a long enough wait for animation and jobs to stop.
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
	r := &w.input
	if !w.compiler.done {
		ms = w.compiler.timeout(ms, time.Now())
	}
	result := C.pollInput(r, C.int(ms), w.handle, w.frame, w.touchpad)
	if !w.compiler.done && w.compiler.finish(ms, result == 0, time.Now()) {
		// GL calls belong on the window thread. Returning glibc's freed
		// pages needs no GL state and can finish while we service input.
		if C.releaseCompiler() != 0 {
			go C.trimCompilerHeap()
		}
	}
	if result <= 0 {
		return event{}, false
	}
	e := event{kind: int(r.kind), x: w.layoutScale.logical(int(r.x)), y: w.layoutScale.logical(int(r.y)), button: int(r.button), clicks: int(r.clicks), ctrl: r.mod&C.QUACK_CONTROL != 0, shift: r.mod&C.KMOD_SHIFT != 0, alt: r.mod&C.KMOD_ALT != 0, dx: float64(r.scrollX), dy: float64(r.scrollY)}
	e.altGr = r.mod&C.KMOD_MODE != 0 || r.mod&C.KMOD_RALT != 0 && e.ctrl
	if w.style == macFrame && r.mod&C.KMOD_GUI != 0 {
		e.command = true
	}
	if e.kind == evWindow {
		if e.button == C.SDL_WINDOWEVENT_DISPLAY_CHANGED {
			w.updateRefreshRate()
		}
		if w.followMonitor {
			w.updateDPI()
		}
		if w.style == macFrame && (e.button == windowResized || e.button == C.SDL_WINDOWEVENT_RESTORED ||
			e.button == C.SDL_WINDOWEVENT_MAXIMIZED || e.button == C.SDL_WINDOWEVENT_SHOWN) {
			// AppKit repositions the buttons on resize and SDL replaces
			// the window style when leaving a fullscreen Space.
			w.titleHeight = 0
		}
		w.updateCorners()
	} else if e.kind == evWheel {
		e.wheelTime = uint32(r.wheelTime)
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
	} else if e.kind == evRaise && r.file != 0 {
		name := cgo.Handle(r.file)
		e.file = name.Value().(string)
		name.Delete()
	} else if e.kind == evKey || e.kind == evText {
		e.key = C.GoString(&r.text[0])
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
	cursorCount
)

// SDL starts with its default arrow. Create and cache other pointer
// shapes on first use, outside the initial window and GL setup.
var systemCursorKinds = [cursorCount]C.SDL_SystemCursor{
	cursorArrow: C.SDL_SYSTEM_CURSOR_ARROW, cursorText: C.SDL_SYSTEM_CURSOR_IBEAM,
	cursorHand: C.SDL_SYSTEM_CURSOR_HAND, cursorWE: C.SDL_SYSTEM_CURSOR_SIZEWE,
	cursorNS: C.SDL_SYSTEM_CURSOR_SIZENS, cursorNWSE: C.SDL_SYSTEM_CURSOR_SIZENWSE,
	cursorNESW: C.SDL_SYSTEM_CURSOR_SIZENESW,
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
	var mx, my C.int
	C.SDL_GetGlobalMouseState(&mx, &my)
	C.SDL_SetWindowPosition(w.handle, mx-C.int(x), my-C.int(y))
	return false
}

func (w *window) maximized() bool {
	return C.SDL_GetWindowFlags(w.handle)&(C.SDL_WINDOW_MAXIMIZED|C.SDL_WINDOW_FULLSCREEN) != 0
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
	if C.SDL_GetWindowFlags(w.handle)&C.SDL_WINDOW_FULLSCREEN != 0 {
		C.SDL_SetWindowFullscreen(w.handle, 0)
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
		return C.postRaise(0) == 1
	}
	name := cgo.NewHandle(file)
	if C.postRaise(C.uintptr_t(name)) == 1 {
		return true
	}
	name.Delete()
	return false
}

func displayDPI(display C.int) float64 {
	var dpi C.float
	if display >= 0 && C.SDL_GetDisplayDPI(display, nil, &dpi, nil) == 0 {
		return float64(dpi)
	}
	return 0
}

// Refresh before storing window geometry or converting the next input event.
// The next render rebuilds the glyph atlas when pixelScale changes.
func (w *window) updateDPI() {
	dpi := displayDPI(C.SDL_GetWindowDisplayIndex(w.handle))
	if dpi <= 0 {
		return
	}
	factor := scale(dpi / 96)
	if factor == w.layoutScale {
		return
	}
	w.layoutScale = factor
	if w.frame != nil {
		w.frame.edge = C.int(factor.px(4))
	}
	C.SDL_SetWindowMinimumSize(w.handle, C.int(factor.px(540)), C.int(factor.px(300)))
}

func (w *window) updateRefreshRate() {
	if w.x11 == nil {
		return
	}
	var mode C.SDL_DisplayMode
	hz := 60
	if C.SDL_GetCurrentDisplayMode(C.SDL_GetWindowDisplayIndex(w.handle), &mode) == 0 && mode.refresh_rate > 0 {
		hz = int(mode.refresh_rate)
	}
	w.scrollClock = scrollClock{interval: time.Second / time.Duration(hz)}
}

func (w *window) rememberWindow(s *session) {
	if C.SDL_GetWindowFlags(w.handle)&(C.SDL_WINDOW_MINIMIZED|C.SDL_WINDOW_MAXIMIZED|C.SDL_WINDOW_FULLSCREEN) != 0 {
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
	var x, y C.int
	C.SDL_GetWindowSize(w.handle, &x, &y)
	var dw, dh C.int
	C.SDL_GL_GetDrawableSize(w.handle, &dw, &dh)
	w.pixelW, w.pixelH = int(dw), int(dh)
	if x > 0 && dw > 0 {
		w.pixelScale = w.layoutScale * (scale(dw) / scale(x))
	}
	return int(math.Ceil(float64(x) / float64(w.layoutScale))), int(math.Ceil(float64(y) / float64(w.layoutScale)))
}
func (w *window) close() {
	if w != nil {
		w.destroy()
	}
	C.SDL_Quit()
}

func (w *window) destroy() {
	C.removeWayland(w.wayland)
	C.removeTouchpad(w.touchpad)
	C.removeX11(w.x11)
	C.SDL_StopTextInput()
	for _, c := range w.cursors {
		if c != nil {
			C.SDL_FreeCursor(c)
		}
	}
	C.SDL_GL_DeleteContext(w.context)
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
	return C.SDL_SetClipboardText(s) == 0
}
func sdlError() error { return errors.New(C.GoString(C.SDL_GetError())) }

var traceStart time.Time

func startup(label string) {
	if !traceStart.IsZero() {
		fmt.Fprintf(traceOut, "%s %s  ", label, time.Since(traceStart))
	}
}
func projectDisplay(saved windowGeometry, fallback C.int) C.int {
	if saved.valid() {
		point := C.SDL_Point{x: C.int(saved.X), y: C.int(saved.Y)}
		return max(0, C.SDL_GetPointDisplayIndex(&point))
	}
	return max(0, fallback)
}

func displayBounds(display C.int) box {
	var area C.SDL_Rect
	if C.SDL_GetDisplayUsableBounds(display, &area) != 0 {
		C.SDL_GetDisplayBounds(display, &area)
	}
	return box{int(area.x), int(area.y), int(area.w), int(area.h)}
}

func (w *window) setTitle(title string) {
	label := C.CString(title)
	C.SDL_SetWindowTitle(w.handle, label)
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
	if w.maximized() {
		return
	}
	display := projectDisplay(s.Window, C.SDL_GetWindowDisplayIndex(w.handle))
	factor := w.layoutScale
	if w.followMonitor {
		if dpi := displayDPI(display); dpi > 0 {
			factor = scale(dpi / 96)
		}
	}
	frame := s.Window.bounds(factor, displayBounds(display))
	C.beginProjectX11(w.x11)
	C.restoreProjectFrame(w.handle, C.SDL_Rect{x: C.int(frame.x), y: C.int(frame.y), w: C.int(frame.w), h: C.int(frame.h)})
	if w.followMonitor {
		w.updateDPI()
	}
	w.updateCorners()
}

// Give the desktop a real close and open transition. Keep SDL running so
// the new window uses the same display connection and monitor.
func (w *window) replaceWithWelcome() (*window, error) {
	display := max(0, C.SDL_GetWindowDisplayIndex(w.handle))
	w.destroy()
	time.Sleep(250 * time.Millisecond) // Let the desktop finish the close animation.
	return createWindow(appName, windowGeometry{}, false, false, true, display)
}

func newWindow(title string, saved windowGeometry, maximized, fullscreen, welcome bool) (*window, error) {
	if C.initVideo() != 0 {
		return nil, sdlError()
	}
	startup("SDL")
	return createWindow(title, saved, maximized, fullscreen, welcome, projectDisplay(saved, 0))
}

func createWindow(title string, saved windowGeometry, maximized, fullscreen, welcome bool, display C.int) (*window, error) {
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_MAJOR_VERSION, 3)
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_MINOR_VERSION, 3)
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_PROFILE_MASK, C.SDL_GL_CONTEXT_PROFILE_CORE)
	C.SDL_GL_SetAttribute(C.SDL_GL_DOUBLEBUFFER, 1)
	driver := C.GoString(C.SDL_GetCurrentVideoDriver())
	var dpi float64
	if driver == "windows" {
		dpi = displayDPI(display)
	}
	factor, followMonitor := desktopScale(driver, dpi)
	area := displayBounds(display)
	var frame box
	if welcome {
		frame = welcomeBounds(factor, area)
	} else {
		frame = saved.bounds(factor, area)
	}
	width, height := frame.w, frame.h
	flags := C.Uint32(C.SDL_WINDOW_OPENGL | C.SDL_WINDOW_RESIZABLE | C.SDL_WINDOW_ALLOW_HIGHDPI | C.SDL_WINDOW_BORDERLESS)
	if driver == "x11" {
		// Advertise synchronized resizing before the window manager maps us.
		flags |= C.SDL_WINDOW_HIDDEN
	} else if driver == "cocoa" {
		// AppKit owns the traffic lights, rounded frame and fullscreen behavior.
		flags &^= C.SDL_WINDOW_BORDERLESS
		flags |= C.SDL_WINDOW_HIDDEN
	}
	if fullscreen {
		flags |= C.SDL_WINDOW_FULLSCREEN_DESKTOP
	} else if maximized {
		flags |= C.SDL_WINDOW_MAXIMIZED
	}
	label := C.CString(title)
	defer C.free(unsafe.Pointer(label))
	startup("DPI")
	var win *C.SDL_Window
	var ctx C.SDL_GLContext
	if driver == "wayland" || driver == "x11" {
		bounds := C.SDL_Rect{x: C.int(frame.x), y: C.int(frame.y), w: C.int(width), h: C.int(height)}
		win = C.alphaWindow(label, bounds, flags, &ctx, C._Bool(driver == "x11"))
	}
	alpha := win != nil
	if win == nil {
		win = C.SDL_CreateWindow(label, C.int(frame.x), C.int(frame.y), C.int(width), C.int(height), flags)
		if win == nil {
			return nil, sdlError()
		}
	}
	if driver == "cocoa" {
		C.layoutMacTitleBar(win, C.int(factor.px(bar)))
	}
	// On Cocoa, SDL_SetWindowIcon replaces the application's Dock icon.
	if driver != "cocoa" || C.hasMacBundleIcon() == 0 {
		img := appIcon(128)
		C.setIcon(win, C.int(img.Rect.Dx()), unsafe.Pointer(&img.Pix[0]))
	}
	C.SDL_SetWindowMinimumSize(win, C.int(min(width, factor.px(540))), C.int(min(height, factor.px(300))))
	startup("window")
	if ctx == nil {
		ctx = C.SDL_GL_CreateContext(win)
		if ctx == nil {
			return nil, sdlError()
		}
	}
	if missing := C.quackLoadOpenGL(); missing != nil {
		return nil, fmt.Errorf("OpenGL 3.3 required: missing %s", C.GoString(missing))
	}
	startup("context")
	w := &window{handle: win, context: ctx, layoutScale: factor, pixelScale: factor, followMonitor: followMonitor, alpha: alpha}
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
	w.x11 = C.installX11(win, C._Bool(welcome))
	if driver == "wayland" {
		w.wayland = C.observeWayland(win, w.frame)
	}
	w.updateCorners()
	if driver == "x11" || driver == "cocoa" || alpha {
		C.SDL_ShowWindow(win)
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

	C.SDL_StartTextInput()
	startup("input")
	if err := w.initGL(); err != nil {
		return nil, err
	}
	if welcome {
		w.initWelcome()
	}
	startup("shaders")
	return w, nil
}

func (w *window) initWelcome() {
	if id := C.x11WindowID(w.handle); id != 0 {
		w.portalParent = fmt.Sprintf("x11:%x", id)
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

const vertexShader = `#version 330 core
layout(location=0) in vec4 rect;
layout(location=1) in vec2 origin;
layout(location=2) in uint tint;
uniform vec2 screen;
uniform float caretFade;
out vec2 uv;
flat out vec4 ink;
flat out int kind;
void main(){
 vec2 size=rect.zw;
 // Negative sample count extends the last minimap cell by its exact
 // fractional height when scrolling past the end is enabled.
 if(origin.x==-2. && origin.y<0.) size.y+=size.y/float((tint&65535u)-1u);
 vec2 d=vec2(gl_VertexID & 1,gl_VertexID >> 1)*size;
 gl_Position=vec4((rect.xy+d)/screen*vec2(2,-2)+vec2(-1,1),0,1);
 uv=(origin+d)/1024.;
 kind=origin.x<0. ? 1 : (origin.x>=1024. ? 2 : 0);
 ink=vec4((tint>>16u)&255u,(tint>>8u)&255u,tint&255u,255u-(tint>>24u))/255.;
 if(origin.x==-3.) ink.a*=1.-caretFade;
 if(origin.x==-2.){
  kind=3;
  vec2 cells=vec2((tint>>16u)&255u,tint&65535u);
  uv=d/size*cells;
  // Keep the first and last samples when reducing the row count.
  ink=vec4(float(tint>>24u),size.y/cells.y,(abs(origin.y)-1.)/max(1.,cells.y-1.),0.);
 }
}`
const fragmentShader = `#version 330 core
in vec2 uv;
flat in vec4 ink;
flat in int kind;
uniform sampler2D atlas;
uniform sampler2D overview;
out vec4 color;
void main(){
 if(kind==3){
  int row=int(floor(uv.y)*ink.z+0.5);
  color=texelFetch(overview,ivec2(int(uv.x),row),0);
  // Keep each token solid and leave a one-pixel gap between rows.
  float stroke=min(ink.x,ink.y-1.);
  color.a*=clamp(stroke+0.5-fract(uv.y)*ink.y,0.,1.);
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
	for typ, src := range map[C.GLenum]string{C.GL_VERTEX_SHADER: vertex, C.GL_FRAGMENT_SHADER: fragment} {
		s := C.glCreateShader(typ)
		str := C.CString(src)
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

func (w *window) initGL() error {
	p, err := linkProgram(vertexShader, fragmentShader)
	if err != nil {
		return err
	}
	w.program = p
	C.glUseProgram(p)
	s := C.CString("screen")
	w.screen = C.glGetUniformLocation(p, s)
	C.free(unsafe.Pointer(s))
	s = C.CString("caretFade")
	w.caretFade = C.glGetUniformLocation(p, s)
	C.free(unsafe.Pointer(s))
	s = C.CString("overview")
	C.glUniform1i(C.glGetUniformLocation(p, s), 1)
	C.free(unsafe.Pointer(s))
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
	if w.alpha {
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

func upload(x, y, w, h int, pix []byte) {
	C.glTexSubImage2D(C.GL_TEXTURE_2D, 0, C.int(x), C.int(y), C.int(w), C.int(h), C.GL_RED, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&pix[0]))
}

// Leave the atlas bound to unit zero. The overview is a single instance
// in the same batch, even when the document contains millions of lines.
func (w *window) uploadMap(first int, pixels []byte) {
	C.glActiveTexture(C.GL_TEXTURE1)
	if !w.mapTexture {
		var tex C.GLuint
		C.glGenTextures(1, &tex)
		C.glBindTexture(C.GL_TEXTURE_2D, tex)
		C.glTexImage2D(C.GL_TEXTURE_2D, 0, C.GL_RGBA8, mapCols, mapRows, 0, C.GL_RGBA, C.GL_UNSIGNED_BYTE, nil)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MIN_FILTER, C.GL_NEAREST)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MAG_FILTER, C.GL_NEAREST)
		w.mapTexture = true
	}
	C.glTexSubImage2D(C.GL_TEXTURE_2D, 0, 0, C.int(first), mapCols, C.int(len(pixels)/mapStride), C.GL_RGBA, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&pixels[0]))
	C.glActiveTexture(C.GL_TEXTURE0)
}
func (w *window) batch(q []quad, fade float32, mask bool) {
	width, height := w.pixelW, w.pixelH
	if len(q) == 0 {
		return
	}
	C.glViewport(0, 0, C.int(width), C.int(height))
	C.glUniform2f(w.screen, C.float(width), C.float(height))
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
	C.SDL_GL_SwapWindow(w.handle)
	C.presentedX11(w.x11)
}
