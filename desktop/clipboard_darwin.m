#import <AppKit/AppKit.h>
#include <stdlib.h>
#include <string.h>

static NSInteger bridgeLastImageChangeCount = -1;

// Copies PNG bytes from NSPasteboard if the clipboard changed and holds a PNG or TIFF image.
// Caller must free(*outData). Returns length in bytes, or 0 if unchanged/no image.
static int bridgeReadClipboardImageOnMain(void **outData) {
    *outData = NULL;
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    if (pb == nil) {
        return 0;
    }
    NSInteger cc = [pb changeCount];
    if (cc == bridgeLastImageChangeCount) {
        return 0;
    }

    NSData *pngData = [pb dataForType:NSPasteboardTypePNG];
    if (pngData == nil || pngData.length == 0) {
        NSData *tiffData = [pb dataForType:NSPasteboardTypeTIFF];
        if (tiffData != nil && tiffData.length > 0) {
            NSBitmapImageRep *rep = [NSBitmapImageRep imageRepWithData:tiffData];
            if (rep != nil) {
                pngData = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
            }
        }
    }

    bridgeLastImageChangeCount = cc;
    if (pngData == nil || pngData.length == 0) {
        return 0;
    }
    if (pngData.length > 8 * 1024 * 1024) {
        return 0;
    }
    void *buf = malloc((size_t)pngData.length);
    if (buf == NULL) {
        return 0;
    }
    memcpy(buf, pngData.bytes, (size_t)pngData.length);
    *outData = buf;
    return (int)pngData.length;
}

int bridgeReadClipboardImage(void **outData) {
    if ([NSThread isMainThread]) {
        return bridgeReadClipboardImageOnMain(outData);
    }
    __block int result = 0;
    __block void *blockBuf = NULL;
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            result = bridgeReadClipboardImageOnMain(&blockBuf);
        }
    });
    *outData = blockBuf;
    return result;
}

static int bridgeWriteClipboardImageOnMain(const void *data, int length) {
    if (data == NULL || length <= 0) {
        return -1;
    }
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    if (pb == nil) {
        return -1;
    }
    NSData *imgData = [NSData dataWithBytes:data length:(NSUInteger)length];
    [pb clearContents];
    BOOL ok = [pb setData:imgData forType:NSPasteboardTypePNG];
    bridgeLastImageChangeCount = [pb changeCount];
    return ok ? 0 : -1;
}

int bridgeWriteClipboardImage(const void *data, int length) {
    if ([NSThread isMainThread]) {
        return bridgeWriteClipboardImageOnMain(data, length);
    }
    __block int result = -1;
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            result = bridgeWriteClipboardImageOnMain(data, length);
        }
    });
    return result;
}
