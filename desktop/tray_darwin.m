#import <AppKit/AppKit.h>

extern void BridgeTrayAction(int action);

@interface BridgeTrayMenuTarget : NSObject
- (void)showBridge:(id)sender;
- (void)quitBridge:(id)sender;
@end

@implementation BridgeTrayMenuTarget
- (void)showBridge:(id)sender {
    BridgeTrayAction(1);
}
- (void)quitBridge:(id)sender {
    BridgeTrayAction(2);
}
@end

static NSStatusItem *bridgeStatusItem;
static BridgeTrayMenuTarget *bridgeMenuTarget;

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
        bridgeStatusItem.button.toolTip = @"Bridge · Everything, connected";

        NSMenu *menu = [[NSMenu alloc] init];
        NSMenuItem *showItem = [[NSMenuItem alloc] initWithTitle:@"Open Bridge" action:@selector(showBridge:) keyEquivalent:@""];
        showItem.target = bridgeMenuTarget;
        [menu addItem:showItem];
        [menu addItem:[NSMenuItem separatorItem]];
        NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"Quit Bridge" action:@selector(quitBridge:) keyEquivalent:@""];
        quitItem.target = bridgeMenuTarget;
        [menu addItem:quitItem];
        bridgeStatusItem.menu = menu;
    });
}

void bridgeTrayStop(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (bridgeStatusItem != nil) {
            [[NSStatusBar systemStatusBar] removeStatusItem:bridgeStatusItem];
            bridgeStatusItem = nil;
            bridgeMenuTarget = nil;
        }
    });
}
