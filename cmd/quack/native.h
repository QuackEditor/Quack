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
