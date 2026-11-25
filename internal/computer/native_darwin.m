//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#import <ImageIO/ImageIO.h>
#import <libproc.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <dlfcn.h>
#include <math.h>
#include "native_darwin.h"
#include <string.h>
#include <stdatomic.h>

struct PilotDesktopCancel { atomic_bool cancelled; };
PilotDesktopCancel *pilot_desktop_cancel_new(void){PilotDesktopCancel *token=malloc(sizeof(*token));if(token)atomic_init(&token->cancelled,false);return token;}
void pilot_desktop_cancel_set(PilotDesktopCancel *token){atomic_store(&token->cancelled,true);}
uint64_t pilot_desktop_display_signature(void){
    CGDirectDisplayID ids[64];uint32_t count=0;
    if(CGGetActiveDisplayList(64,ids,&count)!=kCGErrorSuccess)return 0;
    uint64_t hash=1469598103934665603ULL;
    for(uint32_t i=0;i<count;i++){
        CGRect r=CGDisplayBounds(ids[i]);
        double fields[]={ids[i],r.origin.x,r.origin.y,r.size.width,r.size.height,CGDisplayPixelsWide(ids[i]),CGDisplayPixelsHigh(ids[i])};
        for(size_t j=0;j<sizeof(fields);j++){hash^=((unsigned char *)fields)[j];hash*=1099511628211ULL;}
    }
    return hash;
}
uint32_t pilot_desktop_front_window(void){
    @autoreleasepool {
        pid_t active=[NSWorkspace sharedWorkspace].frontmostApplication.processIdentifier;
        CFArrayRef list=CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly|kCGWindowListExcludeDesktopElements,kCGNullWindowID);
        if(!list)return 0;
        uint32_t found=0;
        for(NSDictionary *w in (__bridge NSArray *)list){if([w[(id)kCGWindowOwnerPID] intValue]==active && [w[(id)kCGWindowLayer] intValue]==0){found=[w[(id)kCGWindowNumber] unsignedIntValue];break;}}
        CFRelease(list);return found;
    }
}
int pilot_desktop_permissions(void) {
    return (CGPreflightScreenCaptureAccess() ? 1 : 0) | (AXIsProcessTrusted() ? 2 : 0);
}
int pilot_desktop_request(int input) {
    if (!input) return CGRequestScreenCaptureAccess();
    @autoreleasepool {
        NSDictionary *options = @{(__bridge NSString *)kAXTrustedCheckOptionPrompt: @YES};
        return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)options);
    }
}
static NSDictionary *bounds_dict(CGRect r) {
    return @{ @"x":@(r.origin.x), @"y":@(r.origin.y), @"width":@(r.size.width), @"height":@(r.size.height) };
}
static NSString *window_identity(NSDictionary *w) {
    pid_t pid = [w[(id)kCGWindowOwnerPID] intValue];
    struct proc_bsdinfo info = {0};
    if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, sizeof(info)) != sizeof(info)) return nil;
    return [NSString stringWithFormat:@"window:%u:%d:%llu.%llu", [w[(id)kCGWindowNumber] unsignedIntValue], pid,
            (unsigned long long)info.pbi_start_tvsec, (unsigned long long)info.pbi_start_tvusec];
}
char *pilot_desktop_state(void) {
    @autoreleasepool {
        NSMutableArray *targets = [NSMutableArray array], *layout = [NSMutableArray array];
        uint32_t count = 0;
        if (CGGetActiveDisplayList(0, NULL, &count) != kCGErrorSuccess || count > 64) return NULL;
        CGDirectDisplayID ids[64];
        if (CGGetActiveDisplayList(64, ids, &count) != kCGErrorSuccess) return NULL;
        for (uint32_t i=0; i<count; i++) {
            NSDictionary *bounds = bounds_dict(CGDisplayBounds(ids[i]));
            NSString *identity = [NSString stringWithFormat:@"display:%u", ids[i]];
            [targets addObject:@{@"id":identity, @"kind":@"display", @"name":[NSString stringWithFormat:@"显示器 %u",i+1], @"bounds":bounds}];
            [layout addObject:@{@"id":identity,@"bounds":bounds,@"pixelsWide":@(CGDisplayPixelsWide(ids[i])),@"pixelsHigh":@(CGDisplayPixelsHigh(ids[i]))}];
        }
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
        if (!list) return NULL;
        pid_t active = [NSWorkspace sharedWorkspace].frontmostApplication.processIdentifier;
        NSString *focus = @"";
        for (NSDictionary *w in (__bridge NSArray *)list) {
            CGRect r;
            if (!CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)w[(id)kCGWindowBounds], &r) || r.size.width<=0 || r.size.height<=0) continue;
            if ([w[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
            NSString *identity = window_identity(w);
            if (!identity) continue;
            NSDictionary *bounds = bounds_dict(r);
            // Include overlays in layout invalidation, but expose only normal
            // application windows as selectable control targets.
            [layout addObject:@{@"id":identity,@"bounds":bounds,@"layer":w[(id)kCGWindowLayer] ?: @0}];
            if ([w[(id)kCGWindowLayer] intValue] != 0) continue;
            NSString *app = w[(id)kCGWindowOwnerName] ?: @"";
            NSString *name = w[(id)kCGWindowName];
            if (!name.length) name = app;
            [targets addObject:@{@"id":identity,@"kind":@"window",@"name":name ?: @"窗口",@"app":app,@"bounds":bounds}];
            if (!focus.length && [w[(id)kCGWindowOwnerPID] intValue] == active) focus = identity;
        }
        CFRelease(list);
        NSData *json = [NSJSONSerialization dataWithJSONObject:@{@"targets":targets,@"layout":layout,@"focus":focus} options:NSJSONWritingSortedKeys error:nil];
        if (!json) return NULL;
        char *out = malloc(json.length+1);
        if (!out) return NULL;
        memcpy(out,json.bytes,json.length);out[json.length]=0;
        return out;
    }
}

// Completion blocks retain this object even if the synchronous caller times
// out. A late result is released by dealloc, never written into expired stack
// storage. ScreenCaptureKit calls run off the Go/UI thread.
@interface PilotDesktopShot : NSObject {
@public dispatch_semaphore_t ready;
@public CGImageRef image;
@public BOOL cancelled;
}
@end
@implementation PilotDesktopShot
- (instancetype)init {if((self=[super init])){ready=dispatch_semaphore_create(0);image=NULL;}return self;}
- (void)dealloc {if(image)CGImageRelease(image);dispatch_release(ready);[super dealloc];}
@end

static CGImageRef modern_capture(int window,uint32_t identity,PilotDesktopCancel *token) API_AVAILABLE(macos(14.0));
static CGImageRef modern_capture(int window,uint32_t identity,PilotDesktopCancel *token) {
    PilotDesktopShot *result=[[PilotDesktopShot alloc] init];
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:YES completionHandler:^(SCShareableContent *content,NSError *error){
        @autoreleasepool {
            @synchronized(result){if(result->cancelled){dispatch_semaphore_signal(result->ready);return;}}
            if(error || !content){dispatch_semaphore_signal(result->ready);return;}
            SCContentFilter *filter=nil;
            if(window){for(SCWindow *w in content.windows){if(w.windowID==identity){filter=[[SCContentFilter alloc] initWithDesktopIndependentWindow:w];break;}}}
            else {for(SCDisplay *d in content.displays){if(d.displayID==identity){filter=[[SCContentFilter alloc] initWithDisplay:d excludingWindows:@[]];break;}}}
            if(!filter){dispatch_semaphore_signal(result->ready);return;}
            SCStreamConfiguration *config=[[SCStreamConfiguration alloc] init];
            config.width=(size_t)ceil(filter.contentRect.size.width*filter.pointPixelScale);
            config.height=(size_t)ceil(filter.contentRect.size.height*filter.pointPixelScale);
            if(config.width==0||config.height==0||config.width>16384||config.height>16384||config.width*config.height>64*1024*1024){[config release];[filter release];dispatch_semaphore_signal(result->ready);return;}
            config.showsCursor=YES;
            config.ignoreShadowsSingleWindow=YES;
            config.ignoreGlobalClipSingleWindow=YES;
            [SCScreenshotManager captureImageWithFilter:filter configuration:config completionHandler:^(CGImageRef captured,NSError *captureError){
                @synchronized(result){if(captured&&!captureError&&!result->cancelled)result->image=CGImageRetain(captured);}
                dispatch_semaphore_signal(result->ready);
            }];
            [config release];[filter release];
        }
    }];
    CGImageRef image=NULL;
    for(int tick=0;tick<50&&!atomic_load(&token->cancelled);tick++){
        if(dispatch_semaphore_wait(result->ready,dispatch_time(DISPATCH_TIME_NOW,100*NSEC_PER_MSEC))==0){
            @synchronized(result){if(result->image&&!atomic_load(&token->cancelled))image=CGImageRetain(result->image);}
            break;
        }
    }
    @synchronized(result){result->cancelled=YES;}
    [result release];return image;
}
static CGImageRef capture_image(int window,uint32_t identity,PilotDesktopCancel *token) {
    @autoreleasepool {
        if(@available(macOS 14.0,*)){return modern_capture(window,identity,token);}
        // macOS 13 compatibility only. The legacy APIs remain available on
        // that OS, but modern SDK headers mark them unavailable for macOS 15.
        // Resolve them only on the older OS; all paths still require TCC.
        if(window){
            typedef CGImageRef(*CaptureWindow)(CGRect,CGWindowListOption,CGWindowID,CGWindowImageOption);
            CaptureWindow capture=(CaptureWindow)dlsym(RTLD_DEFAULT,"CGWindowListCreateImage");
            return capture?capture(CGRectNull,kCGWindowListOptionIncludingWindow,identity,kCGWindowImageBoundsIgnoreFraming|kCGWindowImageBestResolution):NULL;
        }
        typedef CGImageRef(*CaptureDisplay)(CGDirectDisplayID);
        CaptureDisplay capture=(CaptureDisplay)dlsym(RTLD_DEFAULT,"CGDisplayCreateImage");
        return capture?capture(identity):NULL;
    }
}

int pilot_desktop_capture(int window, uint32_t id, PilotDesktopCancel *token, unsigned char **bytes, size_t *length, int *width, int *height) {
    if (!CGPreflightScreenCaptureAccess()) return 0;
    CGImageRef image = capture_image(window,id,token);
    if (!image) return 0;
    *width=(int)CGImageGetWidth(image);*height=(int)CGImageGetHeight(image);
    CFMutableDataRef data=CFDataCreateMutable(NULL,0);
    CGImageDestinationRef dest=CGImageDestinationCreateWithData(data,CFSTR("public.png"),1,NULL);
    int ok=0;
    if (dest) {
        CGImageDestinationAddImage(dest,image,NULL);
        if (CGImageDestinationFinalize(dest)) {
            *length=(size_t)CFDataGetLength(data);
            if (*length<=32*1024*1024) {
                *bytes=malloc(*length);
                if (*bytes) {memcpy(*bytes,CFDataGetBytePtr(data),*length);ok=1;}
            }
        }
        CFRelease(dest);
    }
    CFRelease(data);CGImageRelease(image);return ok;
}
uint32_t pilot_desktop_window_at(double x, double y) {
    @autoreleasepool {
        CFArrayRef list=CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly|kCGWindowListExcludeDesktopElements,kCGNullWindowID);
        if (!list) return 0;
        uint32_t found=0;
        for (NSDictionary *w in (__bridge NSArray *)list) {
            CGRect r;
            if ([w[(id)kCGWindowAlpha] doubleValue]<=0 || !CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)w[(id)kCGWindowBounds],&r)) continue;
            if (CGRectContainsPoint(r,CGPointMake(x,y))) {found=[w[(id)kCGWindowNumber] unsignedIntValue];break;}
        }
        CFRelease(list);return found;
    }
}
static CGEventFlags flags(int modifiers) {
    return ((modifiers&1)?kCGEventFlagMaskControl:0)|((modifiers&2)?kCGEventFlagMaskAlternate:0)|((modifiers&4)?kCGEventFlagMaskCommand:0)|((modifiers&8)?kCGEventFlagMaskShift:0);
}
int pilot_desktop_mouse(int type, int button, int count, double x, double y) {
    CGEventType eventType=kCGEventMouseMoved;
    if (type==1) eventType=button==0?kCGEventLeftMouseDown:button==1?kCGEventRightMouseDown:kCGEventOtherMouseDown;
    if (type==2) eventType=button==0?kCGEventLeftMouseUp:button==1?kCGEventRightMouseUp:kCGEventOtherMouseUp;
    if (type==3) eventType=button==0?kCGEventLeftMouseDragged:button==1?kCGEventRightMouseDragged:kCGEventOtherMouseDragged;
    CGEventRef event=CGEventCreateMouseEvent(NULL,eventType,CGPointMake(x,y),(CGMouseButton)button);
    if (!event) return 0;
    CGEventSetIntegerValueField(event,kCGMouseEventClickState,count);
    CGEventPost(kCGHIDEventTap,event);CFRelease(event);return 1;
}
int pilot_desktop_key(uint16_t code, int down, int modifiers) {
    CGEventRef event=CGEventCreateKeyboardEvent(NULL,code,down);
    if (!event) return 0;
    CGEventSetFlags(event,flags(modifiers));CGEventPost(kCGHIDEventTap,event);CFRelease(event);return 1;
}
int pilot_desktop_text(const uint16_t *text, size_t length, int down) {
    CGEventRef event=CGEventCreateKeyboardEvent(NULL,0,down);
    if (!event) return 0;
    CGEventSetFlags(event,0);CGEventKeyboardSetUnicodeString(event,length,text);
    CGEventPost(kCGHIDEventTap,event);CFRelease(event);return 1;
}
int pilot_desktop_scroll(int x,int y) {
    CGEventRef event=CGEventCreateScrollWheelEvent(NULL,kCGScrollEventUnitPixel,2,-y,-x);
    if (!event) return 0;
    CGEventPost(kCGHIDEventTap,event);CFRelease(event);return 1;
}

int pilot_desktop_focus(uint32_t window) {
    @autoreleasepool {
        if(!AXIsProcessTrusted())return 0;
        CFArrayRef info=CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow,window);
        if(!info)return 0;
        pid_t pid=0;CGRect bounds=CGRectZero;
        for(NSDictionary *entry in (__bridge NSArray *)info){if([entry[(id)kCGWindowNumber] unsignedIntValue]==window){pid=[entry[(id)kCGWindowOwnerPID] intValue];CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)entry[(id)kCGWindowBounds],&bounds);break;}}
        CFRelease(info);if(!pid)return 0;
        AXUIElementRef app=AXUIElementCreateApplication(pid);
        AXUIElementSetMessagingTimeout(app,1.0);
        CFTypeRef windows=NULL;
        if(AXUIElementCopyAttributeValue(app,kAXWindowsAttribute,&windows)!=kAXErrorSuccess || !windows){CFRelease(app);return 0;}
        AXUIElementRef selected=NULL;int matches=0;
        for(id item in (__bridge NSArray *)windows){
            AXUIElementRef candidate=(__bridge AXUIElementRef)item;
            CFTypeRef position=NULL,size=NULL;CGPoint point;CGSize dimensions;
            if(AXUIElementCopyAttributeValue(candidate,kAXPositionAttribute,&position)==kAXErrorSuccess && AXUIElementCopyAttributeValue(candidate,kAXSizeAttribute,&size)==kAXErrorSuccess && position && size && CFGetTypeID(position)==AXValueGetTypeID() && CFGetTypeID(size)==AXValueGetTypeID() && AXValueGetValue(position,kAXValueCGPointType,&point) && AXValueGetValue(size,kAXValueCGSizeType,&dimensions)){
                // AX and WindowServer can round a fractional point differently.
                if(fabs(point.x-bounds.origin.x)<=1&&fabs(point.y-bounds.origin.y)<=1&&fabs(dimensions.width-bounds.size.width)<=1&&fabs(dimensions.height-bounds.size.height)<=1){selected=candidate;matches++;}
            }
            if(position)CFRelease(position);if(size)CFRelease(size);
        }
        int ok=0;
        if(matches==1&&AXUIElementPerformAction(selected,kAXRaiseAction)==kAXErrorSuccess){
            NSRunningApplication *running=[NSRunningApplication runningApplicationWithProcessIdentifier:pid];
            ok=[running activateWithOptions:NSApplicationActivateIgnoringOtherApps];
        }
        CFRelease(windows);CFRelease(app);return ok;
    }
}

// Do not synthesize a gesture on top of keys/buttons already held by the user.
int pilot_desktop_input_held(void) {
 for (int key=0; key<128; key++) if(CGEventSourceKeyState(kCGEventSourceStateCombinedSessionState,(CGKeyCode)key)) return 1;
 for (int button=0; button<5; button++) if(CGEventSourceButtonState(kCGEventSourceStateCombinedSessionState,(CGMouseButton)button)) return 1;
 return 0;
}
