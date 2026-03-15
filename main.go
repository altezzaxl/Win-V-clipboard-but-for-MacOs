package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework Carbon
#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>
#import <CommonCrypto/CommonDigest.h>

static NSMutableArray* g_history = nil;
static NSMutableArray* g_filtered = nil;
static NSMutableSet* g_pinned = nil;
static NSWindow* g_win = nil;
static NSTableView* g_tbl = nil;
static NSSearchField* g_search = nil;
static NSTextField* g_empty = nil;
static id g_del = nil;
static id g_key_monitor = nil;
static BOOL g_dark = YES;
static NSInteger g_selected = -1;

// MARK: - Theme Detection
BOOL is_system_dark_mode(void) {
    NSString* style = [[NSUserDefaults standardUserDefaults] stringForKey:@"AppleInterfaceStyle"];
    return [style isEqualToString:@"Dark"];
}

// MARK: - Clipboard
int get_clipboard_change_count(void) {
    return (int)[[NSPasteboard generalPasteboard] changeCount];
}

void set_clipboard_text(const char* t) {
    NSPasteboard* p = [NSPasteboard generalPasteboard];
    [p clearContents];
    [p setString:[NSString stringWithUTF8String:t] forType:NSPasteboardTypeString];
}

void set_clipboard_image_data(const void* bytes, int length) {
    if (!bytes || length <= 0) return;
    NSData* data = [NSData dataWithBytes:bytes length:(NSUInteger)length];
    NSImage* image = [[NSImage alloc] initWithData:data];
    if (!image) return;

    NSPasteboard* p = [NSPasteboard generalPasteboard];
    [p clearContents];
    if (![p writeObjects:@[image]]) {
        [p setData:data forType:NSPasteboardTypePNG];
    }
}

NSString* sha256_hex(NSData* data) {
    if (!data) return @"";
    unsigned char digest[CC_SHA256_DIGEST_LENGTH];
    CC_SHA256([data bytes], (CC_LONG)[data length], digest);
    NSMutableString* hex = [NSMutableString stringWithCapacity:CC_SHA256_DIGEST_LENGTH * 2];
    for (int i = 0; i < CC_SHA256_DIGEST_LENGTH; i++) {
        [hex appendFormat:@"%02x", digest[i]];
    }
    return hex;
}

NSData* png_data_from_image(NSImage* image) {
    if (!image) return nil;

    NSData* tiffData = [image TIFFRepresentation];
    if (!tiffData) return nil;

    NSBitmapImageRep* rep = [NSBitmapImageRep imageRepWithData:tiffData];
    if (!rep) return nil;

    return [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
}

NSDictionary* make_text_item(NSString* text) {
    if (!text || [text length] == 0) return nil;

    NSData* fpData = [[@"text:" stringByAppendingString:text] dataUsingEncoding:NSUTF8StringEncoding];
    NSString* fingerprint = sha256_hex(fpData);
    return @{
        @"kind": @"text",
        @"text": text,
        @"displayText": text,
        @"fingerprint": fingerprint,
    };
}

NSDictionary* make_image_item(NSData* pngData, NSSize size) {
    if (!pngData || [pngData length] == 0) return nil;

    NSString* displayText = [NSString stringWithFormat:@"Image %.0fx%.0f", size.width, size.height];
    NSString* fingerprint = sha256_hex(pngData);
    return @{
        @"kind": @"image",
        @"displayText": displayText,
        @"fingerprint": fingerprint,
        @"imageData": pngData,
        @"width": @((NSInteger)size.width),
        @"height": @((NSInteger)size.height),
    };
}

NSDictionary* read_clipboard_item(void) {
    NSPasteboard* p = [NSPasteboard generalPasteboard];

    NSString* s = [p stringForType:NSPasteboardTypeString];
    if (s && [s length] > 0) {
        return make_text_item(s);
    }

    NSImage* image = [[NSImage alloc] initWithPasteboard:p];
    if (!image) return nil;

    NSData* pngData = png_data_from_image(image);
    if (!pngData) return nil;

    return make_image_item(pngData, [image size]);
}

// MARK: - History
BOOL is_item_pinned(NSDictionary* item);
void rebuild_filtered(const char* filter);
void close_window(void);
void refresh_list(void);
void copy_selected_item(void);
int get_filtered_count(void);
NSDictionary* get_filtered_item(int idx);
void add_history_item(NSDictionary* item);

void refresh_list(void) {
    if (!g_tbl) return;
    [g_tbl reloadData];
    BOOL hasItems = get_filtered_count() > 0;
    if (g_empty) [g_empty setHidden:hasItems];
    if (!hasItems) {
        g_selected = -1;
        [g_tbl deselectAll:nil];
    } else if (g_selected >= get_filtered_count()) {
        g_selected = get_filtered_count() - 1;
    }
}

void close_window(void) {
    if (g_key_monitor) {
        [NSEvent removeMonitor:g_key_monitor];
        g_key_monitor = nil;
    }
    if (g_win) {
        [g_win orderOut:nil];
        [g_win close];
        g_win = nil;
    }
    g_tbl = nil;
    g_search = nil;
    g_empty = nil;
    g_selected = -1;
}

void copy_selected_item(void) {
    if (g_selected < 0) return;
    NSDictionary* it = get_filtered_item((int)g_selected);
    if (!it) return;

    NSString* kind = it[@"kind"];
    if ([kind isEqualToString:@"image"]) {
        NSData* imageData = it[@"imageData"];
        if (imageData) set_clipboard_image_data([imageData bytes], (int)[imageData length]);
    } else {
        NSString* text = it[@"text"];
        if (text && [text length] > 0) set_clipboard_text([text UTF8String]);
    }

    close_window();
}

BOOL is_item_pinned(NSDictionary* item) {
    if (!item || !g_pinned) return NO;
    NSString* fingerprint = item[@"fingerprint"];
    return fingerprint ? [g_pinned containsObject:fingerprint] : NO;
}

void add_history_item(NSDictionary* item) {
    if (!item) return;
    if (!g_history) g_history = [[NSMutableArray alloc] init];
    if (!g_pinned) g_pinned = [[NSMutableSet alloc] init];

    NSString* fingerprint = item[@"fingerprint"];
    if (fingerprint) {
        NSIndexSet* existing = [g_history indexesOfObjectsPassingTest:^BOOL(id obj, NSUInteger idx, BOOL* stop) {
            NSString* fp = [obj objectForKey:@"fingerprint"];
            return fp && [fp isEqualToString:fingerprint];
        }];
        if ([existing count] > 0) {
            [g_history removeObjectsAtIndexes:existing];
        }
    }

    [g_history insertObject:item atIndex:0];
    if ([g_history count] > 50) {
        NSDictionary* removed = [g_history lastObject];
        NSString* removedFingerprint = removed[@"fingerprint"];
        if (removedFingerprint) [g_pinned removeObject:removedFingerprint];
        [g_history removeLastObject];
    }

    if (g_tbl) {
        dispatch_async(dispatch_get_main_queue(), ^{
            const char* filter = g_search ? [[g_search stringValue] UTF8String] : NULL;
            rebuild_filtered(filter);
            refresh_list();
        });
    }
}

void capture_clipboard(void) {
    NSDictionary* item = read_clipboard_item();
    if (!item) return;
    add_history_item(item);
}

void delete_item(int idx) {
    if (!g_filtered || idx < 0 || (NSUInteger)idx >= [g_filtered count]) return;
    NSDictionary* item = g_filtered[idx];
    NSString* fingerprint = item[@"fingerprint"];
    [g_history removeObject:item];
    if (fingerprint) [g_pinned removeObject:fingerprint];
    if (g_tbl) {
        dispatch_async(dispatch_get_main_queue(), ^{
            NSString* s = g_search ? [g_search stringValue] : @"";
            rebuild_filtered([s UTF8String]);
            refresh_list();
        });
    }
}

void toggle_pin(int idx) {
    if (!g_filtered || idx < 0 || (NSUInteger)idx >= [g_filtered count]) return;
    NSDictionary* item = g_filtered[idx];
    NSString* fingerprint = item[@"fingerprint"];
    if (!fingerprint) return;
    if ([g_pinned containsObject:fingerprint]) {
        [g_pinned removeObject:fingerprint];
    } else {
        [g_pinned addObject:fingerprint];
    }
    if (g_tbl) {
        dispatch_async(dispatch_get_main_queue(), ^{
            NSString* s = g_search ? [g_search stringValue] : @"";
            rebuild_filtered([s UTF8String]);
            refresh_list();
        });
    }
}

// MARK: - Data Source
NSDictionary* get_filtered_item(int idx) {
    if (!g_filtered || idx < 0 || (NSUInteger)idx >= [g_filtered count]) return NULL;
    return g_filtered[idx];
}

int get_filtered_count(void) {
    return g_filtered ? [g_filtered count] : 0;
}

void rebuild_filtered(const char* filter) {
    if (!g_filtered) g_filtered = [[NSMutableArray alloc] init];
    [g_filtered removeAllObjects];

    NSString* filterString = (!filter || strlen(filter) == 0) ? nil : [NSString stringWithUTF8String:filter];

    if (g_history) {
        for (NSDictionary* item in g_history) {
            NSString* displayText = item[@"displayText"] ?: @"";
            if (!is_item_pinned(item)) continue;
            if (!filterString ||
                [displayText rangeOfString:filterString options:NSCaseInsensitiveSearch].location != NSNotFound) {
                [g_filtered addObject:item];
            }
        }
    }

    if (g_history) {
        for (NSDictionary* item in g_history) {
            NSString* displayText = item[@"displayText"] ?: @"";
            if (is_item_pinned(item)) continue;
            if (!filterString ||
                [displayText rangeOfString:filterString options:NSCaseInsensitiveSearch].location != NSNotFound) {
                [g_filtered addObject:item];
            }
        }
    }
}

// MARK: - Custom Cell
@interface ClipboardCell : NSTableCellView
@property (nonatomic, strong) NSTextField* icon;
@property (nonatomic, strong) NSImageView* preview;
@property (nonatomic, strong) NSTextField* label;
@property (nonatomic, strong) NSButton* pinBtn;
@property (nonatomic, strong) NSButton* delBtn;
@end

@implementation ClipboardCell
- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.wantsLayer = YES;
        self.layer.cornerRadius = 10;

        _icon = [[NSTextField alloc] initWithFrame:NSMakeRect(14, 19, 18, 18)];
        [_icon setEditable:NO];
        [_icon setBordered:NO];
        [_icon setBackgroundColor:[NSColor clearColor]];
        [_icon setAlignment:NSTextAlignmentCenter];
        [_icon setFont:[NSFont systemFontOfSize:13 weight:NSFontWeightSemibold]];
        [self addSubview:_icon];

        _preview = [[NSImageView alloc] initWithFrame:NSMakeRect(14, 8, 40, 40)];
        [_preview setImageScaling:NSImageScaleAxesIndependently];
        [_preview setImageAlignment:NSImageAlignCenter];
        [_preview setWantsLayer:YES];
        [[_preview layer] setCornerRadius:8];
        [[_preview layer] setMasksToBounds:YES];
        [[_preview layer] setBorderWidth:1.0];
        [[_preview layer] setBorderColor:[[NSColor separatorColor] colorWithAlphaComponent:0.35].CGColor];
        [_preview setHidden:YES];
        [self addSubview:_preview];

        _label = [[NSTextField alloc] initWithFrame:NSMakeRect(38, 16, 320, 24)];
        [_label setEditable:NO];
        [_label setBordered:NO];
        [_label setBackgroundColor:[NSColor clearColor]];
        [_label setFont:[NSFont systemFontOfSize:14 weight:NSFontWeightMedium]];
        [_label setLineBreakMode:NSLineBreakByTruncatingTail];
        [self addSubview:_label];

        _pinBtn = [[NSButton alloc] initWithFrame:NSMakeRect(364, 16, 24, 24)];
        [_pinBtn setBordered:NO];
        [_pinBtn setFont:[NSFont systemFontOfSize:12 weight:NSFontWeightSemibold]];
        [_pinBtn setTarget:self];
        [_pinBtn setFocusRingType:NSFocusRingTypeNone];
        [self addSubview:_pinBtn];

        _delBtn = [[NSButton alloc] initWithFrame:NSMakeRect(392, 16, 24, 24)];
        [_delBtn setBordered:NO];
        [_delBtn setFont:[NSFont systemFontOfSize:12 weight:NSFontWeightSemibold]];
        [_delBtn setTarget:self];
        [_delBtn setFocusRingType:NSFocusRingTypeNone];
        [self addSubview:_delBtn];
    }
    return self;
}
@end

// MARK: - Table Delegate
@interface TD : NSObject<NSTableViewDataSource, NSTableViewDelegate, NSSearchFieldDelegate>
@end

@implementation TD
- (NSInteger)numberOfRowsInTableView:(NSTableView*)tv {
    return get_filtered_count();
}

- (NSView*)tableView:(NSTableView*)tv viewForTableColumn:(NSTableColumn*)tc row:(NSInteger)r {
    ClipboardCell* cell = [tv makeViewWithIdentifier:@"cell" owner:self];
    if (!cell) {
        cell = [[ClipboardCell alloc] initWithFrame:NSMakeRect(0, 0, 424, 42)];
        [cell setIdentifier:@"cell"];
    }

    NSDictionary* it = get_filtered_item((int)r);
    if (!it) return cell;

    NSString* kind = it[@"kind"] ?: @"text";
    NSString* displayText = it[@"displayText"] ?: @"";
    BOOL pinned = is_item_pinned(it);
    BOOL isImage = [kind isEqualToString:@"image"];

    NSString* display = [displayText length] > 30 ? [[displayText substringToIndex:30] stringByAppendingString:@"..."] : displayText;
    NSString* singleLine = [[display stringByReplacingOccurrencesOfString:@"\n" withString:@" ⏎ "] stringByReplacingOccurrencesOfString:@"\t" withString:@" "];
    [[cell label] setStringValue:display];
    [[cell label] setStringValue:singleLine];
    [[cell label] setTextColor:[NSColor labelColor]];

    if (isImage) {
        NSData* imageData = it[@"imageData"];
        NSImage* previewImage = imageData ? [[NSImage alloc] initWithData:imageData] : nil;
        [[cell preview] setImage:previewImage];
        [[cell preview] setHidden:NO];
        [[cell icon] setHidden:YES];
        [[cell label] setFrame:NSMakeRect(62, 16, 296, 24)];
    } else {
        [[cell preview] setImage:nil];
        [[cell preview] setHidden:YES];
        [[cell icon] setHidden:NO];
        [[cell icon] setStringValue:@"•"];
        [[cell icon] setTextColor:[NSColor secondaryLabelColor]];
        [[cell label] setFrame:NSMakeRect(38, 16, 320, 24)];
    }

    NSString* pinTitle = pinned ? @"−" : @"+";
    NSAttributedString* pinAttr = [[NSAttributedString alloc] initWithString:pinTitle
        attributes:@{NSForegroundColorAttributeName: pinned ? [NSColor systemYellowColor] : [NSColor secondaryLabelColor]}];
    [[cell pinBtn] setAttributedTitle:pinAttr];
    [[cell pinBtn] setAction:@selector(pinClicked:)];
    [[cell pinBtn] setTag:r];

    NSAttributedString* delAttr = [[NSAttributedString alloc] initWithString:@"×"
        attributes:@{NSForegroundColorAttributeName: [NSColor tertiaryLabelColor]}];
    [[cell delBtn] setAttributedTitle:delAttr];
    [[cell delBtn] setAction:@selector(deleteClicked:)];
    [[cell delBtn] setTag:r];

    if (r == g_selected) {
        [[cell layer] setBackgroundColor:[[NSColor selectedContentBackgroundColor] colorWithAlphaComponent:0.82].CGColor];
    } else {
        [[cell layer] setBackgroundColor:[[NSColor controlBackgroundColor] colorWithAlphaComponent:(g_dark ? 0.22 : 0.72)].CGColor];
    }

    return cell;
}

- (CGFloat)tableView:(NSTableView*)tv heightOfRow:(NSInteger)r {
    return 56;
}

- (void)tableViewSelectionDidChange:(NSNotification*)n {
    NSTableView* tv = [n object];
    NSInteger r = [tv selectedRow];
    g_selected = r;
    [g_tbl reloadData];

    NSEvent* event = [NSApp currentEvent];
    if (r >= 0 && event && ([event type] == NSEventTypeLeftMouseDown || [event type] == NSEventTypeLeftMouseUp)) {
        copy_selected_item();
    }
}

- (void)pinClicked:(id)sender {
    NSInteger r = [sender tag];
    toggle_pin((int)r);
}

- (void)deleteClicked:(id)sender {
    NSInteger r = [sender tag];
    delete_item((int)r);
}

- (void)controlTextDidChange:(NSNotification*)n {
    if ([[n object] isEqual:g_search]) {
        NSString* s = [g_search stringValue];
        rebuild_filtered([s UTF8String]);
        refresh_list();
    }
}
@end

void show_window(void) {
    if (g_win) {
        [g_win makeKeyAndOrderFront:nil];
        [g_search becomeFirstResponder];
        return;
    }

    // Detect system theme
    g_dark = is_system_dark_mode();

    NSScreen* sc = [NSScreen mainScreen];
    NSRect f = [sc visibleFrame];
    NSPoint p = [NSEvent mouseLocation];
    CGFloat w = 440;
    CGFloat h = 420;
    CGFloat margin = 12;
    CGFloat wx = fmax(NSMinX(f) + margin, fmin(p.x - (w / 2.0), NSMaxX(f) - w - margin));
    CGFloat wy = fmax(NSMinY(f) + margin, fmin(p.y - (h / 2.0), NSMaxY(f) - h - margin));

    g_win = [[NSPanel alloc] initWithContentRect:NSMakeRect(wx, wy, w, h)
                                        styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskNonactivatingPanel | NSWindowStyleMaskFullSizeContentView
                                          backing:NSBackingStoreBuffered defer:NO];

    [g_win setTitle:@""];
    [g_win setReleasedWhenClosed:NO];
    [g_win setTitlebarAppearsTransparent:YES];
    [g_win setMovableByWindowBackground:YES];
    [g_win setLevel:NSFloatingWindowLevel];
    [g_win setOpaque:NO];
    [g_win setBackgroundColor:[NSColor clearColor]];
    [g_win setCollectionBehavior:NSWindowCollectionBehaviorMoveToActiveSpace];

    NSVisualEffectView* bg = [[NSVisualEffectView alloc] initWithFrame:NSMakeRect(0, 0, w, h)];
    [bg setAutoresizingMask:NSViewWidthSizable | NSViewHeightSizable];
    [bg setMaterial:NSVisualEffectMaterialHUDWindow];
    [bg setBlendingMode:NSVisualEffectBlendingModeBehindWindow];
    [bg setState:NSVisualEffectStateActive];
    [bg setWantsLayer:YES];
    [[bg layer] setCornerRadius:16];
    [[bg layer] setMasksToBounds:YES];
    [[g_win contentView] addSubview:bg];

    [g_win setHasShadow:YES];

    NSTextField* title = [[NSTextField alloc] initWithFrame:NSMakeRect(18, h - 44, 140, 18)];
    [title setEditable:NO];
    [title setBordered:NO];
    [title setBackgroundColor:[NSColor clearColor]];
    [title setStringValue:@"Clipboard"];
    [title setFont:[NSFont systemFontOfSize:13 weight:NSFontWeightSemibold]];
    [title setTextColor:[NSColor secondaryLabelColor]];
    [bg addSubview:title];

    g_search = [[NSSearchField alloc] initWithFrame:NSMakeRect(16, h - 84, w - 32, 34)];
    [g_search setPlaceholderString:@"Search clipboard history"];
    [g_search setTarget:g_del];
    [g_search setDelegate:g_del];
    [g_search setFont:[NSFont systemFontOfSize:15]];
    [bg addSubview:g_search];

    NSScrollView* sv = [[NSScrollView alloc] initWithFrame:NSMakeRect(16, 56, w - 32, h - 152)];
    [sv setHasVerticalScroller:YES];
    [sv setAutoresizingMask:NSViewWidthSizable | NSViewHeightSizable];
    [sv setScrollerStyle:NSScrollerStyleOverlay];
    [sv setBackgroundColor:[NSColor clearColor]];
    [sv setDrawsBackground:NO];

    g_tbl = [[NSTableView alloc] initWithFrame:NSMakeRect(0, 0, w - 32, h - 152)];
    [g_tbl setAllowsEmptySelection:YES];
    [g_tbl setSelectionHighlightStyle:NSTableViewSelectionHighlightStyleNone];
    [g_tbl setIntercellSpacing:NSMakeSize(0, 8)];
    [g_tbl setBackgroundColor:[NSColor clearColor]];
    [g_tbl setUsesAlternatingRowBackgroundColors:NO];
    [g_tbl setHeaderView:nil];
    [g_tbl setFocusRingType:NSFocusRingTypeNone];

    NSTableColumn* col = [[NSTableColumn alloc] initWithIdentifier:@"c"];
    [col setWidth:w - 32];
    [col setMinWidth:w - 32];
    [col setMaxWidth:w - 32];
    [g_tbl addTableColumn:col];

    if (!g_del) g_del = [[TD alloc] init];
    [g_tbl setDataSource:g_del];
    [g_tbl setDelegate:g_del];

    [sv setDocumentView:g_tbl];
    [bg addSubview:sv];

    g_empty = [[NSTextField alloc] initWithFrame:NSMakeRect(16, 170, w - 32, 24)];
    [g_empty setEditable:NO];
    [g_empty setBordered:NO];
    [g_empty setBackgroundColor:[NSColor clearColor]];
    [g_empty setAlignment:NSTextAlignmentCenter];
    [g_empty setFont:[NSFont systemFontOfSize:14]];
    [g_empty setTextColor:[NSColor tertiaryLabelColor]];
    [g_empty setStringValue:@"Clipboard history is empty"];
    [bg addSubview:g_empty];

    NSTextField* footer = [[NSTextField alloc] initWithFrame:NSMakeRect(18, 18, w - 36, 18)];
    [footer setEditable:NO];
    [footer setBordered:NO];
    [footer setBackgroundColor:[NSColor clearColor]];
    [footer setFont:[NSFont systemFontOfSize:12]];
    [footer setTextColor:[NSColor tertiaryLabelColor]];
    [footer setStringValue:@"↩ Copy   •   ↑↓ Navigate   •   ⌘P Pin   •   ⌘⌫ Delete   •   Esc Close"];
    [bg addSubview:footer];

    rebuild_filtered(NULL);
    refresh_list();

    [g_win makeKeyAndOrderFront:nil];
    [g_win orderFrontRegardless];
    [g_search becomeFirstResponder];

    g_key_monitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown handler:^NSEvent* (NSEvent* e) {
        if (!g_win) return e;
        unichar c = [[e charactersIgnoringModifiers] length] ? [[e charactersIgnoringModifiers] characterAtIndex:0] : 0;
        BOOL cmd = ([e modifierFlags] & NSEventModifierFlagCommand) != 0;

        if (c == 27) {
            close_window();
            return nil;
        }
        if ((c == 13 || c == 3) && g_selected >= 0) {
            copy_selected_item();
            return nil;
        }
        if (cmd && (c == 'p' || c == 'P') && g_selected >= 0) {
            toggle_pin((int)g_selected);
            return nil;
        }
        if (cmd && (c == 127 || c == 8) && g_selected >= 0) {
            delete_item((int)g_selected);
            return nil;
        }
        if (c == NSUpArrowFunctionKey && get_filtered_count() > 0) {
            g_selected = g_selected <= 0 ? 0 : g_selected - 1;
            [g_tbl selectRowIndexes:[NSIndexSet indexSetWithIndex:g_selected] byExtendingSelection:NO];
            [g_tbl scrollRowToVisible:g_selected];
            return nil;
        }
        if (c == NSDownArrowFunctionKey && get_filtered_count() > 0) {
            g_selected = g_selected < 0 ? 0 : MIN(g_selected + 1, get_filtered_count() - 1);
            [g_tbl selectRowIndexes:[NSIndexSet indexSetWithIndex:g_selected] byExtendingSelection:NO];
            [g_tbl scrollRowToVisible:g_selected];
            return nil;
        }
        return e;
    }];
}

static OSStatus hk(EventHandlerCallRef n, EventRef e, void* d) {
    dispatch_async(dispatch_get_main_queue(), ^{
        show_window();
    });
    return noErr;
}

int setup_hotkey(void) {
    EventHotKeyID hid = {'cbrd', 1};
    EventTypeSpec et = {kEventClassKeyboard, kEventHotKeyPressed};
    if (InstallApplicationEventHandler(NewEventHandlerUPP(hk), 1, &et, NULL, NULL) != noErr) return -1;
    EventHotKeyRef hr;
    if (RegisterEventHotKey(2, cmdKey, hid, GetApplicationEventTarget(), 0, &hr) != noErr) return -2;
    return 0;
}

void run_app(void) {
    NSApplication* a = [NSApplication sharedApplication];
    [a setActivationPolicy:NSApplicationActivationPolicyAccessory];
    [a run];
}
*/
import "C"
import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func main() {
	runtime.LockOSThread()
	fmt.Println("📋 Clipboard Manager")
	fmt.Println("   Hotkey: Cmd+D")
	fmt.Println("   ↑↓ - навигация, ↵ - выбрать, Esc - закрыть")
	fmt.Println()

	if err := ensureAutoStart(); err != nil {
		fmt.Println("⚠️ Autostart setup error:", err)
	}

	if C.setup_hotkey() != 0 {
		fmt.Println("⚠️ Hotkey error")
	}

	go monitor()
	C.run_app()
}

func monitor() {
	var lastChange C.int = -1
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for range ticker.C {
		change := C.get_clipboard_change_count()
		if change == lastChange {
			continue
		}
		lastChange = change

		C.capture_clipboard()
	}
}

const launchAgentLabel = "com.clipboard.manager"

func ensureAutoStart() error {
	plistPath, err := launchAgentPlistPath()
	if err != nil {
		return err
	}

	binaryPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}

	binaryPath, err = filepath.EvalSymlinks(binaryPath)
	if err != nil {
		binaryPath = filepath.Clean(binaryPath)
	}

	content := buildLaunchAgentPlist(binaryPath)
	changed, err := writeLaunchAgentPlist(plistPath, content)
	if err != nil {
		return err
	}

	if changed {
		fmt.Println("✅ Autostart LaunchAgent updated:", plistPath)
	} else {
		fmt.Println("ℹ️ Autostart LaunchAgent already up to date")
	}

	if launchedByLaunchAgent() {
		fmt.Println("ℹ️ App started by LaunchAgent, skipping self-reload")
		return nil
	}

	loaded, err := isLaunchAgentLoaded()
	if err != nil {
		fmt.Println("⚠️ LaunchAgent status warning:", err)
	}

	if changed || !loaded {
		if err := loadLaunchAgent(plistPath); err != nil {
			fmt.Println("⚠️ LaunchAgent load warning:", err)
		}
	} else {
		fmt.Println("ℹ️ LaunchAgent already loaded")
	}

	return nil
}

func launchedByLaunchAgent() bool {
	return os.Getenv("LAUNCH_JOB_LABEL") == launchAgentLabel
}

func isLaunchAgentLoaded() (bool, error) {
	uid := strconv.Itoa(os.Getuid())
	cmd := exec.Command("/bin/launchctl", "print", "gui/"+uid+"/"+launchAgentLabel)
	output, err := cmd.CombinedOutput()
	if err == nil {
		return true, nil
	}

	text := strings.TrimSpace(string(output))
	if strings.Contains(text, "Could not find service") || strings.Contains(text, "Bad request") {
		return false, nil
	}

	return false, fmt.Errorf("check loaded agent: %s", text)
}

func loadLaunchAgent(plistPath string) error {
	uid := strconv.Itoa(os.Getuid())
	domain := "gui/" + uid

	loaded, _ := isLaunchAgentLoaded()
	if loaded {
		bootout := exec.Command("/bin/launchctl", "bootout", domain, plistPath)
		if output, err := bootout.CombinedOutput(); err != nil {
			text := strings.TrimSpace(string(output))
			if text != "" &&
				!strings.Contains(text, "No such process") &&
				!strings.Contains(text, "Could not find specified service") &&
				!strings.Contains(text, "Input/output error") {
				fmt.Println("ℹ️ launchctl bootout:", text)
			}
		}
	}

	bootstrap := exec.Command("/bin/launchctl", "bootstrap", domain, plistPath)
	if output, err := bootstrap.CombinedOutput(); err == nil {
		return nil
	} else {
		text := strings.TrimSpace(string(output))
		if strings.Contains(text, "already bootstrapped") || strings.Contains(text, "service already loaded") {
			return nil
		}

		fallback := exec.Command("/bin/launchctl", "load", "-w", plistPath)
		fallbackOutput, fallbackErr := fallback.CombinedOutput()
		if fallbackErr == nil {
			return nil
		}

		fmt.Println("⚠️ LaunchAgent load warning:", err)
		return fmt.Errorf("bootstrap failed: %s; fallback load failed: %s", strings.TrimSpace(text), strings.TrimSpace(string(fallbackOutput)))
	}

}

func launchAgentPlistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		currentUser, userErr := user.Current()
		if userErr != nil || currentUser.HomeDir == "" {
			if err != nil {
				return "", fmt.Errorf("resolve home directory: %w", err)
			}
			return "", fmt.Errorf("resolve home directory: %w", userErr)
		}
		home = currentUser.HomeDir
	}

	dir := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create LaunchAgents directory: %w", err)
	}

	return filepath.Join(dir, launchAgentLabel+".plist"), nil
}

func buildLaunchAgentPlist(binaryPath string) []byte {
	escapedPath := escapeXML(binaryPath)
	content := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<false/>
</dict>
</plist>
`, launchAgentLabel, escapedPath)

	return []byte(content)
}

func writeLaunchAgentPlist(plistPath string, content []byte) (bool, error) {
	existing, err := os.ReadFile(plistPath)
	if err == nil && bytes.Equal(existing, content) {
		return false, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("read existing LaunchAgent plist: %w", err)
	}

	if err := os.WriteFile(plistPath, content, 0o644); err != nil {
		return false, fmt.Errorf("write LaunchAgent plist: %w", err)
	}

	return true, nil
}

func escapeXML(s string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"'", "&apos;",
	)
	return replacer.Replace(s)
}
