package main

/*
#cgo pkg-config: sdl2 gl
#define GL_GLEXT_PROTOTYPES 1
#define SDL_DISABLE_IMMINTRIN_H
#define SDL_DISABLE_MMINTRIN_H
#define SDL_DISABLE_XMMINTRIN_H
#define SDL_DISABLE_EMMINTRIN_H
#include <SDL.h>
#include <SDL_opengl.h>
#include <stdlib.h>

// SDL_Event is a C union. Convert only events used by the desktop adapter.
typedef struct {int kind,x,y,button,clicks,mod; float scrollX, scrollY; char text[64];} Input;
static int pollInput(Input *r, int timeout) {
 SDL_Event e;
 if(!SDL_WaitEventTimeout(&e,timeout))return 0;
 r->kind=e.type;
 r->mod=SDL_GetModState();
 switch(e.type){
 case SDL_WINDOWEVENT:r->button=e.window.event;break;
 case SDL_KEYDOWN:
  SDL_strlcpy(r->text,SDL_GetKeyName(e.key.keysym.sym),64);r->mod=e.key.keysym.mod;break;
 case SDL_TEXTINPUT:SDL_strlcpy(r->text,e.text.text,64);break;
 case SDL_MOUSEBUTTONDOWN:case SDL_MOUSEBUTTONUP:
  r->x=e.button.x;r->y=e.button.y;r->clicks=e.button.clicks;r->button=e.button.button;break;
 case SDL_MOUSEMOTION:r->x=e.motion.x;r->y=e.motion.y;break;
 case SDL_MOUSEWHEEL:
  r->scrollX=e.wheel.preciseX;r->scrollY=e.wheel.preciseY;
  if(e.wheel.direction==SDL_MOUSEWHEEL_FLIPPED){r->scrollX*=-1;r->scrollY*=-1;}
  SDL_GetMouseState(&r->x,&r->y);break;
 }
 return 1;
}
static void sources(GLuint shader,const char *src){glShaderSource(shader,1,&src,NULL);}
static void attributes(void){
 glVertexAttribPointer(0,4,GL_FLOAT,GL_FALSE,28,(void*)0);
 glVertexAttribPointer(1,2,GL_FLOAT,GL_FALSE,28,(void*)16);
 glVertexAttribIPointer(2,1,GL_UNSIGNED_INT,28,(void*)24);
 for(int i=0;i<3;i++){glEnableVertexAttribArray(i);glVertexAttribDivisor(i,1);}
}
*/
import "C"

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
	"unsafe"
)

type window struct {
	handle                  *C.SDL_Window
	context                 C.SDL_GLContext
	screen                  C.GLint
	cursors                 [4]*C.SDL_Cursor
	cursor                  int
	input                   C.Input
	renderer                string
	layoutScale, pixelScale scale
	pixelW, pixelH          int
}

const (
	evQuit      = C.SDL_QUIT
	evWindow    = C.SDL_WINDOWEVENT
	evKey       = C.SDL_KEYDOWN
	evText      = C.SDL_TEXTINPUT
	evMouse     = C.SDL_MOUSEMOTION
	evDown      = C.SDL_MOUSEBUTTONDOWN
	evUp        = C.SDL_MOUSEBUTTONUP
	evWheel     = C.SDL_MOUSEWHEEL
	focusGained = C.SDL_WINDOWEVENT_FOCUS_GAINED
	focusLost   = C.SDL_WINDOWEVENT_FOCUS_LOST
	windowClose = C.SDL_WINDOWEVENT_CLOSE
)

type event struct {
	kind, x, y, button, clicks int
	ctrl, shift, alt           bool
	key                        string
	dx, dy                     float64
}

func (w *window) next(ms int) (event, bool) {
	r := &w.input
	if C.pollInput(r, C.int(ms)) == 0 {
		return event{}, false
	}
	e := event{kind: int(r.kind), x: w.layoutScale.logical(int(r.x)), y: w.layoutScale.logical(int(r.y)), button: int(r.button), clicks: int(r.clicks), ctrl: r.mod&C.KMOD_CTRL != 0, shift: r.mod&C.KMOD_SHIFT != 0, alt: r.mod&C.KMOD_ALT != 0, dx: float64(r.scrollX), dy: float64(r.scrollY)}
	if e.kind == evKey || e.kind == evText {
		e.key = C.GoString(&r.text[0])
	}
	return e, true
}
func (w *window) pointer(n int) {
	if w.cursor != n {
		C.SDL_SetCursor(w.cursors[n])
		w.cursor = n
	}
}
func (w *window) title(str string) {
	s := C.CString(str)
	defer C.free(unsafe.Pointer(s))
	C.SDL_SetWindowTitle(w.handle, s)
}
func (w *window) size() (int, int) {
	var x, y C.int
	C.SDL_GetWindowSize(w.handle, &x, &y)
	var dw, dh C.int
	C.SDL_GL_GetDrawableSize(w.handle, &dw, &dh)
	w.pixelW, w.pixelH = int(dw), int(dh)
	if x > 0 && dw > 0 {
		w.pixelScale = w.layoutScale * scale(dw) / scale(x)
	}
	return int(math.Ceil(float64(x) / float64(w.layoutScale))), int(math.Ceil(float64(y) / float64(w.layoutScale)))
}
func (w *window) close() {
	C.SDL_StopTextInput()
	for _, c := range w.cursors {
		C.SDL_FreeCursor(c)
	}
	C.SDL_GL_DeleteContext(w.context)
	C.SDL_DestroyWindow(w.handle)
	C.SDL_Quit()
}
func clipboard() string {
	s := C.SDL_GetClipboardText()
	defer C.SDL_free(unsafe.Pointer(s))
	return C.GoString(s)
}
func copyText(text string) {
	s := C.CString(text)
	defer C.free(unsafe.Pointer(s))
	C.SDL_SetClipboardText(s)
}
func sdlError() error { return errors.New(C.GoString(C.SDL_GetError())) }

var traceStart time.Time

func startup(label string) {
	if !traceStart.IsZero() {
		fmt.Fprintf(os.Stderr, "%s %s  ", label, time.Since(traceStart))
	}
}
func newWindow(width, height int, maximized, fullscreen bool) (*window, error) {
	if C.SDL_Init(C.SDL_INIT_VIDEO) != 0 {
		return nil, sdlError()
	}
	startup("SDL")
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_MAJOR_VERSION, 3)
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_MINOR_VERSION, 3)
	C.SDL_GL_SetAttribute(C.SDL_GL_CONTEXT_PROFILE_MASK, C.SDL_GL_CONTEXT_PROFILE_CORE)
	C.SDL_GL_SetAttribute(C.SDL_GL_DOUBLEBUFFER, 1)
	factor := scale(desktopScale(C.GoString(C.SDL_GetCurrentVideoDriver())))
	width, height = factor.px(width), factor.px(height)
	var area C.SDL_Rect
	if C.SDL_GetDisplayUsableBounds(0, &area) == 0 {
		width = min(width, int(area.w)*92/100)
		height = min(height, int(area.h)*90/100)
	}
	flags := C.Uint32(C.SDL_WINDOW_OPENGL | C.SDL_WINDOW_RESIZABLE | C.SDL_WINDOW_ALLOW_HIGHDPI)
	if fullscreen {
		flags |= C.SDL_WINDOW_FULLSCREEN_DESKTOP
	} else if maximized {
		flags |= C.SDL_WINDOW_MAXIMIZED
	}
	label := C.CString("QC")
	defer C.free(unsafe.Pointer(label))
	startup("DPI")
	win := C.SDL_CreateWindow(label, C.SDL_WINDOWPOS_CENTERED, C.SDL_WINDOWPOS_CENTERED, C.int(width), C.int(height), flags)
	if win == nil {
		return nil, sdlError()
	}
	C.SDL_SetWindowMinimumSize(win, C.int(min(width, factor.px(540))), C.int(min(height, factor.px(300))))
	startup("window")
	ctx := C.SDL_GL_CreateContext(win)
	if ctx == nil {
		return nil, sdlError()
	}
	startup("context")
	w := &window{handle: win, context: ctx, layoutScale: factor, pixelScale: factor}
	w.renderer = C.GoString((*C.char)(unsafe.Pointer(C.glGetString(C.GL_RENDERER))))
	if strings.Contains(strings.ToLower(w.renderer), "llvmpipe") || strings.Contains(strings.ToLower(w.renderer), "softpipe") {
		fmt.Fprintln(os.Stderr, "QC: software OpenGL driver:", w.renderer)
	}
	C.SDL_GL_SetSwapInterval(1)
	for i, k := range []C.SDL_SystemCursor{C.SDL_SYSTEM_CURSOR_ARROW, C.SDL_SYSTEM_CURSOR_IBEAM, C.SDL_SYSTEM_CURSOR_HAND, C.SDL_SYSTEM_CURSOR_SIZEWE} {
		w.cursors[i] = C.SDL_CreateSystemCursor(k)
	}
	C.SDL_StartTextInput()
	startup("input")
	if err := w.initGL(); err != nil {
		return nil, err
	}
	startup("shaders")
	return w, nil
}

const vertexShader = `#version 330 core
layout(location=0) in vec4 rect;
layout(location=1) in vec2 origin;
layout(location=2) in uint tint;
uniform vec2 screen;
out vec2 uv;
flat out vec3 ink;
flat out int solid;
void main(){
 vec2 d=vec2(gl_VertexID & 1,gl_VertexID >> 1)*rect.zw;
 gl_Position=vec4((rect.xy+d)/screen*vec2(2,-2)+vec2(-1,1),0,1);
 uv=(origin+d)/1024.;
 solid=int(origin.x<0.);
 ink=vec3(tint>>16u,(tint>>8u)&255u,tint&255u)/255.;
}`
const fragmentShader = `#version 330 core
in vec2 uv;
flat in vec3 ink;
flat in int solid;
uniform sampler2D atlas;
out vec4 color;
void main(){
 color=vec4(ink,solid==1 ? 1. : texture(atlas,uv).r);
}`

func (w *window) initGL() error {
	p := C.glCreateProgram()
	for typ, src := range map[C.GLenum]string{C.GL_VERTEX_SHADER: vertexShader, C.GL_FRAGMENT_SHADER: fragmentShader} {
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
			return errors.New(C.GoString(&log[0]))
		}
		C.glAttachShader(p, s)
		C.glDeleteShader(s)
	}
	C.glLinkProgram(p)
	var ok C.GLint
	C.glGetProgramiv(p, C.GL_LINK_STATUS, &ok)
	if ok == 0 {
		return errors.New("OpenGL shader link failed")
	}
	C.glUseProgram(p)
	s := C.CString("screen")
	w.screen = C.glGetUniformLocation(p, s)
	C.free(unsafe.Pointer(s))
	var vao, vbo, tex C.GLuint
	C.glGenVertexArrays(1, &vao)
	C.glBindVertexArray(vao)
	C.glGenBuffers(1, &vbo)
	C.glBindBuffer(C.GL_ARRAY_BUFFER, vbo)
	C.attributes()
	C.glGenTextures(1, &tex)
	C.glBindTexture(C.GL_TEXTURE_2D, tex)
	C.glTexImage2D(C.GL_TEXTURE_2D, 0, C.GL_R8, 1024, 1024, 0, C.GL_RED, C.GL_UNSIGNED_BYTE, nil)
	C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MIN_FILTER, C.GL_NEAREST)
	C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MAG_FILTER, C.GL_NEAREST)
	C.glPixelStorei(C.GL_UNPACK_ALIGNMENT, 1)
	C.glEnable(C.GL_BLEND)
	C.glBlendFunc(C.GL_SRC_ALPHA, C.GL_ONE_MINUS_SRC_ALPHA)
	return nil
}
func upload(x, y, w, h int, pix []byte) {
	C.glTexSubImage2D(C.GL_TEXTURE_2D, 0, C.int(x), C.int(y), C.int(w), C.int(h), C.GL_RED, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&pix[0]))
}
func (w *window) batch(q []quad) {
	width, height := w.pixelW, w.pixelH
	if len(q) == 0 {
		return
	}
	C.glViewport(0, 0, C.int(width), C.int(height))
	C.glUniform2f(w.screen, C.float(width), C.float(height))
	C.glBufferData(C.GL_ARRAY_BUFFER, C.GLsizeiptr(len(q)*28), unsafe.Pointer(&q[0]), C.GL_STREAM_DRAW)
	C.glDrawArraysInstanced(C.GL_TRIANGLE_STRIP, 0, 4, C.int(len(q)))
}
func (w *window) present() {
	C.SDL_GL_SwapWindow(w.handle)
}
