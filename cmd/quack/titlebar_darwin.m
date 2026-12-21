#import <AppKit/AppKit.h>
#include <string.h>
#define SDL_MAIN_HANDLED
#include <SDL.h>
#include <SDL_syswm.h>

int hasMacBundleIcon(void) {
    @autoreleasepool {
        return [[NSBundle mainBundle] objectForInfoDictionaryKey:@"CFBundleIconFile"] != nil;
    }
}

void layoutMacTitleBar(SDL_Window *win, int height) {
    @autoreleasepool {
        SDL_SysWMinfo info;
        SDL_VERSION(&info.version);
        if (!SDL_GetWindowWMInfo(win, &info) || info.subsystem != SDL_SYSWM_COCOA) return;
        NSWindow *window = info.info.cocoa.window;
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
        NSView *group = close.superview;
        NSView *bar = group.superview;
        if (!bar || !bar.superview || group != mini.superview || group != zoom.superview ||
            bar == window.contentView.superview || NSHeight(bar.frame) > NSHeight(window.frame)/2) return;

        NSRect rect = bar.frame;
        rect.origin.y = NSMaxY(rect) - height;
        rect.size.height = height;
        bar.frame = rect;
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
            [button setFrameOrigin:origin];
        }
    }
}

char *pickFolder(void) {
    @autoreleasepool {
        NSOpenPanel *panel = [NSOpenPanel openPanel];
        panel.canChooseDirectories = YES;
        panel.canChooseFiles = NO;
        panel.allowsMultipleSelection = NO;
        panel.prompt = @"Open";
        if ([panel runModal] != NSModalResponseOK) return NULL;
        return strdup(panel.URL.fileSystemRepresentation);
    }
}
