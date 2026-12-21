#import <AppKit/AppKit.h>
#import <stdlib.h>
#import <string.h>

char* bridgeOpenNativePanel(const char* title, int allowFiles, int allowDirs, int allowMultiple) {
    __block char *resultJSON = NULL;

    void (^work)(void) = ^{
        @autoreleasepool {
            [NSApp activateIgnoringOtherApps:YES];

            NSOpenPanel *panel = [NSOpenPanel openPanel];
            if (title != NULL && title[0] != '\0') {
                NSString *nsTitle = [NSString stringWithUTF8String:title];
                if (nsTitle != nil) {
                    panel.title = nsTitle;
                    panel.message = nsTitle;
                }
            }
            panel.canChooseFiles = allowFiles ? YES : NO;
            panel.canChooseDirectories = allowDirs ? YES : NO;
            panel.allowsMultipleSelection = allowMultiple ? YES : NO;
            panel.canCreateDirectories = allowDirs ? YES : NO;
            panel.resolvesAliases = YES;

            NSModalResponse resp = [panel runModal];
            NSMutableArray<NSString *> *paths = [NSMutableArray array];
            if (resp == NSModalResponseOK) {
                for (NSURL *url in panel.URLs) {
                    if (url.path != nil) {
                        [paths addObject:url.path];
                    }
                }
            }

            NSData *jsonData = [NSJSONSerialization dataWithJSONObject:paths options:0 error:nil];
            if (jsonData != nil && jsonData.length > 0) {
                char *buf = (char *)malloc(jsonData.length + 1);
                if (buf != NULL) {
                    memcpy(buf, jsonData.bytes, jsonData.length);
                    buf[jsonData.length] = '\0';
                    resultJSON = buf;
                }
            }
            if (resultJSON == NULL) {
                resultJSON = strdup("[]");
            }
        }
    };

    if ([NSThread isMainThread]) {
        work();
    } else {
        dispatch_sync(dispatch_get_main_queue(), work);
    }

    return resultJSON;
}
