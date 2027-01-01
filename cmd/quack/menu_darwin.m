#import <AppKit/AppKit.h>
#define SDL_MAIN_HANDLED
#include <SDL3/SDL.h>

@interface QuackMenu : NSObject
@end

@implementation QuackMenu
+ (void)about:(NSMenuItem *)sender {
    [NSApp orderFrontStandardAboutPanelWithOptions:@{
        NSAboutPanelOptionApplicationName: @"Quack",
        NSAboutPanelOptionApplicationVersion: sender.representedObject,
        NSAboutPanelOptionVersion: @""
    }];
}

+ (void)settings:(NSMenuItem *)sender {
    // SDL already dispatched Command-comma to Quack's shortcut handler
    // before AppKit processed the menu key equivalent.
    if (NSApp.currentEvent.type == NSEventTypeKeyDown &&
        (NSApp.currentEvent.modifierFlags & NSEventModifierFlagCommand) &&
        [NSApp.currentEvent.charactersIgnoringModifiers isEqualToString:@","]) return;

    SDL_Event event = { .type = (Uint32)sender.tag };
    SDL_PushEvent(&event);
}
@end

void installMacMenu(const char *version, Uint32 settingsEvent) {
    @autoreleasepool {
        NSMenu *menu = NSApp.mainMenu.itemArray.firstObject.submenu;
        for (NSMenuItem *item in menu.itemArray) {
            if (item.action == @selector(orderFrontStandardAboutPanel:)) {
                item.title = @"About Quack";
                item.representedObject = [NSString stringWithUTF8String:version];
                item.target = [QuackMenu class];
                item.action = @selector(about:);
            } else if ([item.keyEquivalent isEqualToString:@","]) {
                item.title = @"Settings…";
                item.tag = settingsEvent;
                item.target = [QuackMenu class];
                item.action = @selector(settings:);
            }
        }
    }
}
