#import <Foundation/Foundation.h>

int formatLocalDateTime(int64_t seconds, char *out, size_t size) {
    @autoreleasepool {
        NSDate *date = [NSDate dateWithTimeIntervalSince1970:seconds];
        NSString *text = [NSDateFormatter localizedStringFromDate:date
                                                       dateStyle:NSDateFormatterMediumStyle
                                                       timeStyle:NSDateFormatterMediumStyle];
        return [text getCString:out maxLength:size encoding:NSUTF8StringEncoding];
    }
}
