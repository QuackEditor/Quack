#import <Foundation/Foundation.h>

int trashPath(const char *path) {
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
        return [[NSFileManager defaultManager] trashItemAtURL:url resultingItemURL:NULL error:NULL];
    }
}
