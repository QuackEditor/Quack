#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#define SDL_MAIN_HANDLED
#include <SDL.h>
#include <SDL_syswm.h>

void setNativeCorners(SDL_Window *win, int radius) {
    @autoreleasepool {
        SDL_SysWMinfo info;
        SDL_VERSION(&info.version);
        if (!SDL_GetWindowWMInfo(win, &info) || info.subsystem != SDL_SYSWM_COCOA) return;
        NSWindow *window = info.info.cocoa.window;
        NSView *view = window.contentView;
        // Keep SDL's content view and responder chain intact. Core Animation
        // clips the backing layer in points, including on Retina displays.
        [CATransaction begin];
        [CATransaction setDisableActions:YES];
        window.opaque = radius == 0;
        window.backgroundColor = radius ? NSColor.clearColor : NSColor.windowBackgroundColor;
        view.wantsLayer = YES;
        view.layer.cornerRadius = radius;
        view.layer.masksToBounds = radius != 0;
        window.hasShadow = radius != 0;
        [CATransaction commit];
        [window invalidateShadow];
    }
}
