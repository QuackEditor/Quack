#define GL_SILENCE_DEPRECATION
#import <OpenGL/gl3.h>
#import <OpenGL/OpenGL.h>
#import <OpenGL/CGLIOSurface.h>
#import <IOSurface/IOSurface.h>
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#import <objc/runtime.h>
#define SDL_MAIN_HANDLED
#include <SDL3/SDL.h>

// Copy the completed back buffer to a surface Core Animation can retain.
// Flip the GL origin in the blit, without reading pixels back to the CPU.
static IOSurfaceRef resizeSurface(int width, int height) {
    IOSurfaceRef surface = IOSurfaceCreate((CFDictionaryRef)@{
        (id)kIOSurfaceWidth: @(width), (id)kIOSurfaceHeight: @(height),
        (id)kIOSurfaceBytesPerElement: @4, (id)kIOSurfacePixelFormat: @((uint32_t)'BGRA')
    });
    if (!surface) return NULL;
    GLuint texture = 0, target = 0;
    glGenTextures(1, &texture);
    glBindTexture(GL_TEXTURE_RECTANGLE, texture);
    CGLError err = CGLTexImageIOSurface2D(CGLGetCurrentContext(), GL_TEXTURE_RECTANGLE,
        GL_RGBA, width, height, GL_BGRA, GL_UNSIGNED_INT_8_8_8_8_REV, surface, 0);
    glBindTexture(GL_TEXTURE_RECTANGLE, 0);
    if (!err) {
        glGenFramebuffers(1, &target);
        glBindFramebuffer(GL_DRAW_FRAMEBUFFER, target);
        glFramebufferTexture2D(GL_DRAW_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_RECTANGLE, texture, 0);
    }
    if (target && glCheckFramebufferStatus(GL_DRAW_FRAMEBUFFER) == GL_FRAMEBUFFER_COMPLETE) {
        glBlitFramebuffer(0, 0, width, height, 0, height, width, 0, GL_COLOR_BUFFER_BIT, GL_NEAREST);
        glFinish();
    } else {
        CFRelease(surface);
        surface = NULL;
    }
    glBindFramebuffer(GL_DRAW_FRAMEBUFFER, 0);
    glDeleteFramebuffers(1, &target);
    glDeleteTextures(1, &texture);
    return surface;
}

// Reattach the drawable while the last resize frame still covers it. The
// window server can otherwise keep sampling a pre-resize GL surface.
@interface QuackResizeView : NSView
@end

@implementation QuackResizeView
- (void)viewDidEndLiveResize {
    [super viewDidEndLiveResize];
    NSOpenGLContext *gl = NSOpenGLContext.currentContext;
    NSView *view = self.window.contentView;
    if (view && gl.view == view) {
        [gl clearDrawable];
        [gl setView:view];
        [gl update];
        view.needsDisplay = YES;
    }
}
@end

static char resizeKey;

static NSWindow *macWindow(SDL_Window *win) {
    return SDL_GetPointerProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_COCOA_WINDOW_POINTER, NULL);
}

// Cocoa can expose the same size again immediately after windowDidResize.
// Core Animation already owns the frame, so skip the second draw and copy.
bool macResizeCovered(SDL_Window *win) {
    NSWindow *window = macWindow(win);
    return window.inLiveResize && objc_getAssociatedObject(window.contentView, &resizeKey) != nil;
}

// A normal GL swap and AppKit's resize can reach the compositor one frame
// apart. During a drag, commit the pixels and bounds in the same transaction.
// Keep the last layer until the first regular swap after mouse-up.
void swapWindow(SDL_Window *win, int width, int height) {
    @autoreleasepool {
        NSWindow *window = macWindow(win);
        NSView *view = window.contentView;
        NSView *cover = objc_getAssociatedObject(view, &resizeKey);
        IOSurfaceRef surface = window.inLiveResize && view.superview ? resizeSurface(width, height) : NULL;
        if (surface) {
            [CATransaction begin];
            [CATransaction setDisableActions:YES];
            if (!cover) {
                // AppKit rebuilds the frame view's layer order when native
                // controls change. Give it a sibling view to keep in order.
                cover = [[[QuackResizeView alloc] initWithFrame:view.frame] autorelease];
                cover.layer = [CALayer layer];
                cover.wantsLayer = YES;
                [view.superview addSubview:cover positioned:NSWindowAbove relativeTo:view];
                objc_setAssociatedObject(view, &resizeKey, cover, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
            }
            cover.frame = view.frame;
            cover.layer.contentsScale = window.backingScaleFactor;
            cover.layer.contents = (id)surface;
            [CATransaction commit];
            CFRelease(surface);
        } else {
            SDL_GL_SwapWindow(win);
            if (cover) {
                [cover removeFromSuperview];
                view.needsDisplay = YES;
                objc_setAssociatedObject(view, &resizeKey, nil, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
            }
        }
    }
}
