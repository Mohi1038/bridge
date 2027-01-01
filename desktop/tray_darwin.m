#import <AppKit/AppKit.h>

extern void BridgeTrayAction(int action);
extern void BridgeTrayRefreshMenu(void);
extern void BridgeTraySelectPeer(const char *deviceId);
extern void BridgeTrayDroppedFiles(const char *jsonPaths);

@interface BridgeTrayMenuTarget : NSObject <NSMenuDelegate>
- (void)showBridge:(id)sender;
- (void)quitBridge:(id)sender;
- (void)sendClipboard:(id)sender;
- (void)sendFiles:(id)sender;
- (void)toggleClipboard:(id)sender;
- (void)selectPeer:(NSMenuItem *)sender;
@end

@implementation BridgeTrayMenuTarget
- (void)showBridge:(id)sender {
    BridgeTrayAction(1);
}
- (void)quitBridge:(id)sender {
    BridgeTrayAction(2);
}
- (void)sendClipboard:(id)sender {
    BridgeTrayAction(3);
}
- (void)sendFiles:(id)sender {
    BridgeTrayAction(4);
}
- (void)toggleClipboard:(id)sender {
    BridgeTrayAction(5);
}
- (void)selectPeer:(NSMenuItem *)sender {
    NSString *devId = sender.representedObject;
    if (devId != nil && devId.length > 0) {
        BridgeTraySelectPeer(devId.UTF8String);
    }
}
- (void)menuWillOpen:(NSMenu *)menu {
    BridgeTrayRefreshMenu();
}
@end

@interface BridgeTrayDropView : NSView <NSDraggingDestination>
@property (nonatomic, assign) NSStatusBarButton *hostButton;
@end

@implementation BridgeTrayDropView
- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (self) {
        [self registerForDraggedTypes:@[NSPasteboardTypeFileURL]];
    }
    return self;
}
- (NSView *)hitTest:(NSPoint)point {
    // Allow normal mouse clicks to pass straight through to NSStatusBarButton so the menu opens.
    return nil;
}
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)sender {
    if (self.hostButton != nil) {
        [self.hostButton highlight:YES];
    }
    return NSDragOperationCopy;
}
- (void)draggingExited:(id<NSDraggingInfo>)sender {
    if (self.hostButton != nil) {
        [self.hostButton highlight:NO];
    }
}
- (void)draggingEnded:(id<NSDraggingInfo>)sender {
    if (self.hostButton != nil) {
        [self.hostButton highlight:NO];
    }
}
- (BOOL)performDragOperation:(id<NSDraggingInfo>)sender {
    if (self.hostButton != nil) {
        [self.hostButton highlight:NO];
    }
    NSPasteboard *pb = [sender draggingPasteboard];
    NSArray<NSURL *> *urls = [pb readObjectsForClasses:@[[NSURL class]]
                                               options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
    if (urls == nil || urls.count == 0) {
        return NO;
    }
    NSMutableArray<NSString *> *paths = [NSMutableArray arrayWithCapacity:urls.count];
    for (NSURL *u in urls) {
        if (u.fileURL && u.path != nil) {
            [paths addObject:u.path];
        }
    }
    if (paths.count == 0) {
        return NO;
    }
    NSData *data = [NSJSONSerialization dataWithJSONObject:paths options:0 error:nil];
    if (data == nil) {
        return NO;
    }
    NSString *json = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
    BridgeTrayDroppedFiles(json.UTF8String);
    return YES;
}
@end

static NSStatusItem *bridgeStatusItem;
static BridgeTrayMenuTarget *bridgeMenuTarget;
static NSMenu *bridgeMenu;

static void bridgePopulateMenu(NSDictionary *state) {
    if (bridgeMenu == nil || bridgeMenuTarget == nil) {
        return;
    }
    [bridgeMenu removeAllItems];

    NSInteger onlineCount = [state[@"onlineCount"] integerValue];
    BOOL clipPaused = [state[@"clipboardPaused"] boolValue];
    NSString *defaultPeer = state[@"defaultPeerName"];
    NSArray *peers = state[@"peers"];

    NSString *hdrTitle = onlineCount > 0
        ? [NSString stringWithFormat:@"Bridge · %ld online", (long)onlineCount]
        : @"Bridge · No devices online";
    NSMenuItem *hdr = [[NSMenuItem alloc] initWithTitle:hdrTitle action:nil keyEquivalent:@""];
    hdr.enabled = NO;
    [bridgeMenu addItem:hdr];

    if ([peers isKindOfClass:[NSArray class]] && peers.count > 0) {
        for (NSDictionary *p in peers) {
            BOOL online = [p[@"online"] boolValue];
            NSString *name = p[@"name"] ?: @"Device";
            NSString *devId = p[@"deviceId"] ?: @"";
            id battObj = p[@"batteryLevel"];
            BOOL charging = [p[@"charging"] boolValue];
            NSMutableString *label = [NSMutableString stringWithFormat:@"%@ %@", online ? @"●" : @"○", name];
            if ([battObj isKindOfClass:[NSNumber class]]) {
                [label appendFormat:@" · %ld%%%@", (long)[battObj integerValue], charging ? @" ⚡" : @""];
            }
            NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:label action:@selector(selectPeer:) keyEquivalent:@""];
            item.target = bridgeMenuTarget;
            item.representedObject = devId;
            [bridgeMenu addItem:item];
        }
    }

    [bridgeMenu addItem:[NSMenuItem separatorItem]];

    NSString *clipTitle = (defaultPeer != nil && defaultPeer.length > 0)
        ? [NSString stringWithFormat:@"Send Clipboard to %@", defaultPeer]
        : @"Send Clipboard…";
    NSMenuItem *clipItem = [[NSMenuItem alloc] initWithTitle:clipTitle action:@selector(sendClipboard:) keyEquivalent:@""];
    clipItem.target = bridgeMenuTarget;
    [bridgeMenu addItem:clipItem];

    NSMenuItem *sendFilesItem = [[NSMenuItem alloc] initWithTitle:@"Send Files…" action:@selector(sendFiles:) keyEquivalent:@""];
    sendFilesItem.target = bridgeMenuTarget;
    [bridgeMenu addItem:sendFilesItem];

    NSMenuItem *toggleClipItem = [[NSMenuItem alloc] initWithTitle:clipPaused ? @"Resume Clipboard Sync" : @"Pause Clipboard Sync"
                                                            action:@selector(toggleClipboard:)
                                                     keyEquivalent:@""];
    toggleClipItem.target = bridgeMenuTarget;
    [bridgeMenu addItem:toggleClipItem];

    [bridgeMenu addItem:[NSMenuItem separatorItem]];

    NSMenuItem *showItem = [[NSMenuItem alloc] initWithTitle:@"Open Bridge" action:@selector(showBridge:) keyEquivalent:@""];
    showItem.target = bridgeMenuTarget;
    [bridgeMenu addItem:showItem];

    NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"Quit Bridge" action:@selector(quitBridge:) keyEquivalent:@""];
    quitItem.target = bridgeMenuTarget;
    [bridgeMenu addItem:quitItem];
}

void bridgeTrayUpdateMenu(const char *jsonState) {
    if (jsonState == NULL) {
        return;
    }
    NSData *data = [NSData dataWithBytes:jsonState length:strlen(jsonState)];
    NSDictionary *state = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
    if (![state isKindOfClass:[NSDictionary class]]) {
        return;
    }
    if ([NSThread isMainThread]) {
        bridgePopulateMenu(state);
    } else {
        dispatch_async(dispatch_get_main_queue(), ^{
            bridgePopulateMenu(state);
        });
    }
}

void bridgeTrayStart(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (bridgeStatusItem != nil) {
            return;
        }

        bridgeMenuTarget = [[BridgeTrayMenuTarget alloc] init];
        bridgeStatusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
        if (@available(macOS 11.0, *)) {
            NSImage *image = [NSImage imageWithSystemSymbolName:@"link" accessibilityDescription:@"Bridge"];
            image.template = YES;
            bridgeStatusItem.button.image = image;
        } else {
            bridgeStatusItem.button.title = @"Bridge";
        }
        bridgeStatusItem.button.toolTip = @"Bridge · Drop files to send to default device";

        if (bridgeStatusItem.button.window != nil) {
            NSView *contentView = bridgeStatusItem.button.window.contentView;
            BridgeTrayDropView *dropView = [[BridgeTrayDropView alloc] initWithFrame:contentView.bounds];
            dropView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
            dropView.hostButton = bridgeStatusItem.button;
            [contentView addSubview:dropView];
        } else {
            [bridgeStatusItem.button registerForDraggedTypes:@[NSPasteboardTypeFileURL]];
        }

        bridgeMenu = [[NSMenu alloc] init];
        bridgeMenu.delegate = bridgeMenuTarget;
        bridgePopulateMenu(@{@"onlineCount": @0, @"clipboardPaused": @NO, @"peers": @[]});
        bridgeStatusItem.menu = bridgeMenu;
    });
}

void bridgeTrayStop(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (bridgeStatusItem != nil) {
            [[NSStatusBar systemStatusBar] removeStatusItem:bridgeStatusItem];
            bridgeStatusItem = nil;
            bridgeMenu = nil;
            bridgeMenuTarget = nil;
        }
    });
}
