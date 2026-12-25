//go:build darwin && cgo

package main

// The menu bar on macOS (the H next to the clock): NSStatusItem with ⚡N / !N beside the H and a menu with the agents
// working now (RUNNING), what waits on the user (WAITING ON YOU), Open HobStack and Quit HobStack. The notification
// loop sends the state (menuState as JSON) every 5 s through setMenuState; the menu is rebuilt from the latest state
// when it opens (menuNeedsUpdate:).
// Cocoa needs the main thread: init blocks the main goroutine on it, main runs the application (start) in a
// goroutine and the Cocoa loop ([NSApp run]) on the main thread until stopMenuBar. No icon in the Dock
// (NSApplicationActivationPolicyAccessory). The Objective-C code lives here, in the preamble (no //export in this
// file); the functions called from the menu are in menubar_exports_darwin.go.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>

extern void goMenuOpen(void);
extern int hsTerminatePending(void); // window_darwin.go
extern void hsReplyTerminate(void);
extern void goMenuQuit(void);
extern void goMenuOpenURL(char *url);

static NSStatusItem *hsItem;
static NSDictionary *hsState; // the latest menuState (main thread only); nil = not sent yet

static void hsBuildMenu(NSMenu *menu);

@interface HSMenuTarget : NSObject <NSMenuDelegate>
@end
@implementation HSMenuTarget
- (void)open:(id)sender { goMenuOpen(); }
- (void)quit:(id)sender { goMenuQuit(); }
- (void)openURL:(NSMenuItem *)sender {
	NSString *u = sender.representedObject;
	if ([u isKindOfClass:[NSString class]]) goMenuOpenURL((char *)[u UTF8String]);
}
- (void)menuNeedsUpdate:(NSMenu *)menu { hsBuildMenu(menu); }
@end

static HSMenuTarget *hsTarget;

// hsHeader: a section title (RUNNING / WAITING ON YOU), grey and small like the system's.
static NSMenuItem *hsHeader(NSString *title) {
	if (@available(macOS 14.0, *)) return [NSMenuItem sectionHeaderWithTitle:title];
	NSMenuItem *it = [NSMenuItem new];
	it.attributedTitle = [[NSAttributedString alloc] initWithString:title attributes:@{
		NSFontAttributeName: [NSFont boldSystemFontOfSize:11], NSForegroundColorAttributeName: [NSColor secondaryLabelColor]}];
	it.enabled = NO;
	return it;
}

// hsRow: "● <text>⇥<age>", the age right-aligned; a click opens the row's URL.
static NSMenuItem *hsRow(NSDictionary *r, NSColor *dot) {
	NSString *text = [r[@"text"] isKindOfClass:[NSString class]] ? r[@"text"] : @"";
	NSString *right = [r[@"right"] isKindOfClass:[NSString class]] ? r[@"right"] : @"";
	NSMutableParagraphStyle *ps = [NSMutableParagraphStyle new];
	ps.tabStops = @[[[NSTextTab alloc] initWithTextAlignment:NSTextAlignmentRight location:430 options:@{}]];
	ps.lineBreakMode = NSLineBreakByTruncatingTail;
	NSFont *font = [NSFont menuFontOfSize:0];
	NSMutableAttributedString *s = [NSMutableAttributedString new];
	[s appendAttributedString:[[NSAttributedString alloc] initWithString:@"● " attributes:@{
		NSFontAttributeName: [NSFont systemFontOfSize:9], NSForegroundColorAttributeName: dot, NSBaselineOffsetAttributeName: @1.5}]];
	[s appendAttributedString:[[NSAttributedString alloc] initWithString:text attributes:@{NSFontAttributeName: font}]];
	if (right.length > 0) {
		[s appendAttributedString:[[NSAttributedString alloc] initWithString:[@"\t" stringByAppendingString:right] attributes:@{
			NSFontAttributeName: [NSFont monospacedDigitSystemFontOfSize:font.pointSize - 1 weight:NSFontWeightRegular],
			NSForegroundColorAttributeName: [NSColor secondaryLabelColor]}]];
	}
	[s addAttribute:NSParagraphStyleAttributeName value:ps range:NSMakeRange(0, s.length)];
	NSMenuItem *it = [[NSMenuItem alloc] initWithTitle:text action:@selector(openURL:) keyEquivalent:@""];
	it.attributedTitle = s;
	it.target = hsTarget;
	it.representedObject = r[@"url"];
	return it;
}

// hsMore: "+N more", opens HobStack.
static NSMenuItem *hsMore(NSNumber *n, NSString *url) {
	NSString *t = [NSString stringWithFormat:@"+%ld more", (long)n.integerValue];
	NSMenuItem *it = [[NSMenuItem alloc] initWithTitle:t action:@selector(openURL:) keyEquivalent:@""];
	it.attributedTitle = [[NSAttributedString alloc] initWithString:t attributes:@{
		NSFontAttributeName: [NSFont menuFontOfSize:0], NSForegroundColorAttributeName: [NSColor secondaryLabelColor]}];
	it.target = hsTarget;
	it.representedObject = url;
	return it;
}

// hsSection adds a header, its rows and "+N more"; nothing when the section is empty.
static void hsSection(NSMenu *menu, NSString *title, id rows, id more, NSString *url, NSColor *dot, BOOL redOK) {
	if (![rows isKindOfClass:[NSArray class]] || [rows count] == 0) return;
	[menu addItem:hsHeader(title)];
	for (NSDictionary *r in rows) {
		if (![r isKindOfClass:[NSDictionary class]]) continue;
		NSColor *c = (redOK && [r[@"red"] boolValue]) ? [NSColor systemRedColor] : dot;
		[menu addItem:hsRow(r, c)];
	}
	if ([more isKindOfClass:[NSNumber class]] && [more integerValue] > 0) [menu addItem:hsMore(more, url)];
	[menu addItem:[NSMenuItem separatorItem]];
}

// hsBuildMenu fills the menu from the latest state (called when it opens).
static void hsBuildMenu(NSMenu *menu) {
	[menu removeAllItems];
	NSDictionary *st = hsState;
	if (st != nil) {
		NSString *url = [st[@"openUrl"] isKindOfClass:[NSString class]] ? st[@"openUrl"] : @"";
		hsSection(menu, @"Running", st[@"run"], st[@"moreRun"], url, [NSColor systemGreenColor], NO);
		hsSection(menu, @"Waiting on you", st[@"wait"], st[@"moreWait"], url, [NSColor systemOrangeColor], YES);
	}
	NSMenuItem *open = [[NSMenuItem alloc] initWithTitle:@"Open HobStack" action:@selector(open:) keyEquivalent:@""];
	open.target = hsTarget;
	[menu addItem:open];
	[menu addItem:[NSMenuItem separatorItem]];
	NSMenuItem *quit = [[NSMenuItem alloc] initWithTitle:@"Quit HobStack" action:@selector(quit:) keyEquivalent:@"q"];
	quit.target = hsTarget;
	[menu addItem:quit];
}

// hsCount: a symbol and a number for the status item's title ("bolt.fill 3").
static void hsCount(NSMutableAttributedString *s, NSString *symbol, NSInteger n) {
	if (n <= 0) return;
	NSImage *img = [NSImage imageWithSystemSymbolName:symbol accessibilityDescription:nil];
	if (img != nil) {
		NSImageSymbolConfiguration *cfg = [NSImageSymbolConfiguration configurationWithPointSize:11 weight:NSFontWeightSemibold];
		img = [img imageWithSymbolConfiguration:cfg];
		NSTextAttachment *a = [NSTextAttachment new];
		a.image = img;
		[s appendAttributedString:[[NSAttributedString alloc] initWithString:@" "]];
		[s appendAttributedString:[NSAttributedString attributedStringWithAttachment:a]];
	}
	[s appendAttributedString:[[NSAttributedString alloc] initWithString:[NSString stringWithFormat:@"%ld", (long)n]
		attributes:@{NSFontAttributeName: [NSFont monospacedDigitSystemFontOfSize:13 weight:NSFontWeightMedium]}]];
}

// hsSetMenu keeps the new state and redraws the counts beside the H (the JSON is copied before the dispatch).
static void hsSetMenu(const char *json) {
	NSData *data = [NSData dataWithBytes:json length:strlen(json)];
	dispatch_async(dispatch_get_main_queue(), ^{
		id st = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
		if (![st isKindOfClass:[NSDictionary class]]) return;
		hsState = st;
		if (hsItem == nil) return;
		NSMutableAttributedString *t = [NSMutableAttributedString new];
		hsCount(t, @"bolt.fill", [st[@"running"] integerValue]);
		hsCount(t, @"exclamationmark.circle.fill", [st[@"needs"] integerValue]);
		hsItem.button.attributedTitle = t;
		hsItem.button.imagePosition = t.length > 0 ? NSImageLeft : NSImageOnly;
		hsItem.button.toolTip = [NSString stringWithFormat:@"HobStack · %ld working · %ld waiting on you",
			(long)[st[@"running"] integerValue], (long)[st[@"needs"] integerValue]];
	});
}

static void hsRunApp(void) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		[NSApp run];
	}
}

static void hsShowStatusItem(const void *png, int len) {
	NSData *data = [NSData dataWithBytes:png length:len]; // the copy, before dispatch
	dispatch_async(dispatch_get_main_queue(), ^{
		if (hsItem != nil) return;
		hsTarget = [HSMenuTarget new];
		hsItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
		NSImage *img = [[NSImage alloc] initWithData:data];
		[img setSize:NSMakeSize(18, 18)];
		[img setTemplate:YES]; // white / black depending on the bar's theme
		hsItem.button.image = img;
		hsItem.button.toolTip = @"HobStack";
		hsItem.button.imagePosition = NSImageOnly;
		NSMenu *menu = [NSMenu new];
		menu.delegate = hsTarget;
		hsBuildMenu(menu);
		hsItem.menu = menu;
	});
}

// hsConfirm: called from the menu, so on the main thread. 1 = Quit.
static int hsConfirm(const char *text) {
	NSAlert *a = [NSAlert new];
	a.messageText = @"Quit HobStack?";
	a.informativeText = [NSString stringWithUTF8String:text];
	[a addButtonWithTitle:@"Quit"];
	[a addButtonWithTitle:@"Cancel"];
	[NSApp activateIgnoringOtherApps:YES];
	return [a runModal] == NSAlertFirstButtonReturn ? 1 : 0;
}

// hsStopApp removes the icon and stops the loop; [NSApp stop:] only takes effect after an event, so we send one.
static void hsStopApp(void) {
	if (hsTerminatePending()) { // Quit from Dock / logout: macOS waits for the answer, then exits on its own
		hsReplyTerminate();
		return;
	}
	dispatch_async(dispatch_get_main_queue(), ^{
		if (hsItem != nil) {
			[[NSStatusBar systemStatusBar] removeStatusItem:hsItem];
			hsItem = nil;
		}
		[NSApp stop:nil];
		NSEvent *e = [NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0
			timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0];
		[NSApp postEvent:e atStart:YES];
	});
}
*/
import "C"

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
	"unsafe"
)

func init() { runtime.LockOSThread() } // the main goroutine stays on the main thread (required by Cocoa)

//go:embed menubar.png
var menubarPNG []byte

// menuHooks: what Open / Quit do; startTray sets them once HobStack listens on the port.
var menuHooks struct {
	sync.Mutex
	open, quit func()
	active     func() int
	openURL    func(url string) // a row of the menu (the task / project), set by notifyLoop
	last       []byte           // the state last sent (an unchanged one is not sent again)
}

// menuBarAvailable: on macOS (cgo build) start runs with the menu bar.
func menuBarAvailable() bool { return true }

// runMenuBar runs the Cocoa loop on the main thread until stopMenuBar.
func runMenuBar() {
	installAppDelegate() // Dock / reopen / Quit from Dock (window_darwin.go)
	C.hsRunApp()
}

func stopMenuBar() { C.hsStopApp() }

type tray struct{}

// startTray puts the H in the menu bar (when HobStack is ready); the icon disappears at stopMenuBar.
func startTray(open, quit func(), active func() int) *tray {
	menuHooks.Lock()
	menuHooks.open, menuHooks.quit, menuHooks.active = open, quit, active
	menuHooks.Unlock()
	C.hsShowStatusItem(unsafe.Pointer(&menubarPNG[0]), C.int(len(menubarPNG)))
	return &tray{}
}

func (*tray) Close() {}

// confirmQuit: with agents working, it asks (on the main thread, called from the menu).
func confirmQuit(n int) bool {
	text := C.CString(fmt.Sprintf("%d agent(s) are working right now. Their tasks go back to Queued and continue the next time HobStack starts.", n))
	defer C.free(unsafe.Pointer(text))
	return C.hsConfirm(text) == 1
}

// setMenuState sends the menu bar's state (counts and rows) to Cocoa; openURL is what a row's click does.
func setMenuState(m menuState, openURL func(url string)) {
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	menuHooks.Lock()
	menuHooks.openURL = openURL
	same := string(b) == string(menuHooks.last)
	menuHooks.last = b
	menuHooks.Unlock()
	if same {
		return
	}
	cs := C.CString(string(b))
	defer C.free(unsafe.Pointer(cs))
	C.hsSetMenu(cs)
}
