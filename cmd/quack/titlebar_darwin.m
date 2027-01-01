#import <AppKit/AppKit.h>
#include <string.h>
#define SDL_MAIN_HANDLED
#include <SDL3/SDL.h>

int hasMacBundleIcon(void) {
    @autoreleasepool {
        return [[NSBundle mainBundle] objectForInfoDictionaryKey:@"CFBundleIconFile"] != nil;
    }
}

// Keep AppKit's frame, title bar and the first GL swap in one transaction.
// SDL uses the top left of the primary display, AppKit the bottom left.
bool beginMacProjectFrame(SDL_Window *win, SDL_Rect b) {
    @autoreleasepool {
        NSWindow *window = SDL_GetPointerProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_COCOA_WINDOW_POINTER, NULL);
        NSScreen *primary = NSScreen.screens.firstObject;
        if (!window || !primary || (window.styleMask & NSWindowStyleMaskFullScreen)) return false;
        NSRect content = NSMakeRect(b.x, NSMaxY(primary.frame) - b.y - b.h, b.w, b.h);
        [NSAnimationContext beginGrouping];
        NSAnimationContext.currentContext.duration = 0;
        NSAnimationContext.currentContext.allowsImplicitAnimation = NO;
        [window setFrame:[window frameRectForContentRect:content] display:NO animate:NO];
        return true;
    }
}

void endMacProjectFrame(void) {
    @autoreleasepool {
        [NSAnimationContext endGrouping];
    }
}

void layoutMacTitleBar(SDL_Window *win, int height) {
    @autoreleasepool {
        NSWindow *window = SDL_GetPointerProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_COCOA_WINDOW_POINTER, NULL);
        if (!window) return;
        NSWindowStyleMask style = window.styleMask;
        if (!(style & NSWindowStyleMaskTitled) || (style & NSWindowStyleMaskFullScreen)) return;

        if (!(style & NSWindowStyleMaskFullSizeContentView)) {
            // Preserve the saved SDL client rectangle. Changing the style can
            // also disconnect SDL's input listener from the responder chain.
            NSRect content = [window contentRectForFrameRect:window.frame];
            NSView *view = window.contentView;
            NSResponder *listener = view.nextResponder;
            view.nextResponder = nil;
            window.styleMask = style | NSWindowStyleMaskFullSizeContentView;
            view.nextResponder = listener;
            window.titleVisibility = NSWindowTitleHidden;
            window.titlebarAppearsTransparent = YES;
            if (@available(macOS 11.0, *)) {
                window.titlebarSeparatorStyle = NSTitlebarSeparatorStyleNone;
            }
            [window setFrame:[window frameRectForContentRect:content] display:NO];
        }

        // Keep the actual AppKit buttons and their native actions. Align
        // their container with the tab row when the standard group exists.
        NSButton *close = [window standardWindowButton:NSWindowCloseButton];
        NSButton *mini = [window standardWindowButton:NSWindowMiniaturizeButton];
        NSButton *zoom = [window standardWindowButton:NSWindowZoomButton];
        close.hidden = mini.hidden = zoom.hidden = (height == 0);
        if (height == 0) return;
        NSView *group = close.superview;
        NSView *bar = group.superview;
        if (!bar || !bar.superview || group != mini.superview || group != zoom.superview ||
            bar == window.contentView.superview || NSHeight(bar.frame) > NSHeight(window.frame)/2) return;

        NSRect rect = bar.frame;
        rect.origin.y = NSMaxY(rect) - height;
        rect.size.height = height;
        if (!NSEqualRects(bar.frame, rect)) bar.frame = rect;
        // AppKit can keep its own button group at the bottom of the
        // expanded title bar. Center in window coordinates, in points.
        [bar layoutSubtreeIfNeeded];
        NSPoint center = NSMakePoint(16, NSHeight(window.frame) - height / 2);
        NSPoint anchor = [group convertPoint:center fromView:nil];
        CGFloat offset = anchor.x - NSMinX(close.frame);
        for (NSButton *button in @[close, mini, zoom]) {
            NSPoint origin = button.frame.origin;
            origin.x += offset;
            origin.y = round(anchor.y - NSHeight(button.frame) / 2);
            if (!NSEqualPoints(button.frame.origin, origin)) [button setFrameOrigin:origin];
        }
    }
}

char *pickProjectPath(bool workspace) {
    @autoreleasepool {
        NSOpenPanel *panel = [NSOpenPanel openPanel];
        panel.canChooseDirectories = !workspace;
        panel.canChooseFiles = workspace;
        if (workspace) {
            panel.title = @"Open Workspace";
            panel.allowedFileTypes = @[@"quack-workspace"];
        }
        panel.allowsMultipleSelection = NO;
        panel.prompt = @"Open";
        if ([panel runModal] != NSModalResponseOK) return NULL;
        return strdup(panel.URL.fileSystemRepresentation);
    }
}
