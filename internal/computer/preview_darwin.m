//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>
#include <stdatomic.h>
#include "preview_darwin.h"

static char *preview_dup_nsstring(NSString *s) {
    if (!s) return NULL;
    const char *utf8 = [s UTF8String];
    if (!utf8) return NULL;
    size_t len = strlen(utf8);
    char *copy = (char *)malloc(len + 1);
    if (!copy) return NULL;
    memcpy(copy, utf8, len + 1);
    return copy;
}

int sable_screen_recording_preflight(void) {
    return CGPreflightScreenCaptureAccess() ? 1 : 0;
}

int sable_screen_recording_request(void) {
    return CGRequestScreenCaptureAccess() ? 1 : 0;
}

void sable_bundle_info(char **out_bundle_id, char **out_bundle_path) {
    if (out_bundle_id) *out_bundle_id = NULL;
    if (out_bundle_path) *out_bundle_path = NULL;
    @autoreleasepool {
        NSBundle *main = [NSBundle mainBundle];
        if (!main) return;
        if (out_bundle_id && main.bundleIdentifier) {
            *out_bundle_id = preview_dup_nsstring(main.bundleIdentifier);
        }
        if (out_bundle_path && main.bundlePath) {
            *out_bundle_path = preview_dup_nsstring(main.bundlePath);
        }
    }
}

int sable_window_alive(uint32_t window_id) {
    if (window_id == 0) return 0;
    @autoreleasepool {
        CFArrayRef info = CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, (CGWindowID)window_id);
        if (!info) return 0;
        int alive = (CFArrayGetCount(info) > 0) ? 1 : 0;
        CFRelease(info);
        return alive;
    }
}

API_AVAILABLE(macos(14.0))
@interface SablePreviewStreamDelegate : NSObject <SCStreamOutput, SCStreamDelegate> {
@public
    uint64_t handleID;
    atomic_bool stopped;
    SCStream *stream;
    dispatch_queue_t sampleQueue;
}
@end

API_AVAILABLE(macos(14.0))
@implementation SablePreviewStreamDelegate

- (instancetype)initWithHandleID:(uint64_t)hid {
    self = [super init];
    if (self) {
        handleID = hid;
        atomic_init(&stopped, false);
        stream = nil;
        sampleQueue = dispatch_queue_create("sable.computer.preview.scstream", DISPATCH_QUEUE_SERIAL);
    }
    return self;
}

- (void)dealloc {
    if (stream) {
        [stream release];
        stream = nil;
    }
    if (sampleQueue) {
        dispatch_release(sampleQueue);
        sampleQueue = nil;
    }
    [super dealloc];
}

- (void)stream:(SCStream *)s didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer ofType:(SCStreamOutputType)type {
    (void)s;
    if (type != SCStreamOutputTypeScreen || atomic_load(&stopped)) {
        return;
    }
    if (!CMSampleBufferIsValid(sampleBuffer)) {
        return;
    }
    CVImageBufferRef imageBuffer = CMSampleBufferGetImageBuffer(sampleBuffer);
    if (!imageBuffer) {
        return;
    }
    if (CVPixelBufferLockBaseAddress(imageBuffer, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) {
        return;
    }

    size_t width = CVPixelBufferGetWidth(imageBuffer);
    size_t height = CVPixelBufferGetHeight(imageBuffer);
    size_t bytesPerRow = CVPixelBufferGetBytesPerRow(imageBuffer);
    unsigned char *src = (unsigned char *)CVPixelBufferGetBaseAddress(imageBuffer);

    if (src && width > 0 && height > 0 && width <= 4096 && height <= 4096) {
        size_t dstSize = width * height * 4;
        unsigned char *rgba = (unsigned char *)malloc(dstSize);
        if (rgba) {
            for (size_t y = 0; y < height; y++) {
                const unsigned char *srcRow = src + y * bytesPerRow;
                unsigned char *dstRow = rgba + y * width * 4;
                for (size_t x = 0; x < width; x++) {
                    // Convert BGRA -> RGBA for Go image.RGBA.
                    dstRow[x * 4 + 0] = srcRow[x * 4 + 2];
                    dstRow[x * 4 + 1] = srcRow[x * 4 + 1];
                    dstRow[x * 4 + 2] = srcRow[x * 4 + 0];
                    dstRow[x * 4 + 3] = srcRow[x * 4 + 3];
                }
            }
            if (!atomic_load(&stopped)) {
                sablePreviewOnFrame(handleID, rgba, (int)width, (int)height);
            }
            free(rgba);
        }
    }

    CVPixelBufferUnlockBaseAddress(imageBuffer, kCVPixelBufferLock_ReadOnly);
}

- (void)stream:(SCStream *)s didStopWithError:(NSError *)error {
    (void)s;
    if (atomic_exchange(&stopped, true)) {
        return;
    }
    NSString *msg = error ? [error localizedDescription] : @"ScreenCaptureKit stream stopped";
    char *cmsg = preview_dup_nsstring(msg);
    sablePreviewOnError(handleID, cmsg);
    if (cmsg) free(cmsg);
}

@end

void *sable_preview_stream_start(
    uint64_t handle_id,
    uint32_t window_id,
    int max_dimension,
    int fps,
    char **out_err
) {
    if (out_err) *out_err = NULL;
    if (!CGPreflightScreenCaptureAccess()) {
        if (out_err) *out_err = preview_dup_nsstring(@"screen recording permission not granted");
        return NULL;
    }
    if (@available(macOS 14.0, *)) {
        @autoreleasepool {
            if (max_dimension <= 0) max_dimension = 960;
            if (fps <= 0) fps = 10;

            __block SCWindow *targetWindow = nil;
            __block NSError *contentErr = nil;
            dispatch_semaphore_t contentSem = dispatch_semaphore_create(0);

            [SCShareableContent getShareableContentExcludingDesktopWindows:YES onScreenWindowsOnly:NO completionHandler:^(SCShareableContent *content, NSError *error) {
                if (error) {
                    contentErr = [error retain];
                } else if (content) {
                    for (SCWindow *w in content.windows) {
                        if (w.windowID == window_id) {
                            targetWindow = [w retain];
                            break;
                        }
                    }
                }
                dispatch_semaphore_signal(contentSem);
            }];

            if (dispatch_semaphore_wait(contentSem, dispatch_time(DISPATCH_TIME_NOW, 3 * NSEC_PER_SEC)) != 0) {
                dispatch_release(contentSem);
                if (out_err) *out_err = preview_dup_nsstring(@"timed out enumerating ScreenCaptureKit windows");
                return NULL;
            }
            dispatch_release(contentSem);

            if (contentErr || !targetWindow) {
                NSString *msg = contentErr ? [contentErr localizedDescription] : @"window not found in ScreenCaptureKit";
                if (contentErr) [contentErr release];
                if (targetWindow) [targetWindow release];
                if (out_err) *out_err = preview_dup_nsstring(msg);
                return NULL;
            }

            SCContentFilter *filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:targetWindow];
            [targetWindow release];

            double rawW = ceil(filter.contentRect.size.width * filter.pointPixelScale);
            double rawH = ceil(filter.contentRect.size.height * filter.pointPixelScale);
            if (rawW <= 0 || rawH <= 0) {
                [filter release];
                if (out_err) *out_err = preview_dup_nsstring(@"window has empty bounds");
                return NULL;
            }
            double scale = 1.0;
            double maxSide = (rawW > rawH) ? rawW : rawH;
            if (maxSide > (double)max_dimension) {
                scale = (double)max_dimension / maxSide;
            }
            size_t outW = (size_t)fmax(2.0, floor(rawW * scale));
            size_t outH = (size_t)fmax(2.0, floor(rawH * scale));
            // Keep dimensions even for hardware scaler stability.
            if (outW % 2 == 1) outW++;
            if (outH % 2 == 1) outH++;

            SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
            config.width = outW;
            config.height = outH;
            config.minimumFrameInterval = CMTimeMake(1, fps);
            config.showsCursor = YES;
            config.pixelFormat = kCVPixelFormatType_32BGRA;
            config.queueDepth = 3;

            SablePreviewStreamDelegate *delegate = [[SablePreviewStreamDelegate alloc] initWithHandleID:handle_id];
            SCStream *stream = [[SCStream alloc] initWithFilter:filter configuration:config delegate:delegate];
            delegate->stream = stream;
            [config release];
            [filter release];

            NSError *addErr = nil;
            BOOL added = [stream addStreamOutput:delegate type:SCStreamOutputTypeScreen sampleHandlerQueue:delegate->sampleQueue error:&addErr];
            if (!added) {
                NSString *msg = addErr ? [addErr localizedDescription] : @"failed to add SCStream output";
                [delegate release];
                if (out_err) *out_err = preview_dup_nsstring(msg);
                return NULL;
            }

            __block NSError *startErr = nil;
            dispatch_semaphore_t startSem = dispatch_semaphore_create(0);
            [stream startCaptureWithCompletionHandler:^(NSError *error) {
                if (error) startErr = [error retain];
                dispatch_semaphore_signal(startSem);
            }];

            if (dispatch_semaphore_wait(startSem, dispatch_time(DISPATCH_TIME_NOW, 3 * NSEC_PER_SEC)) != 0) {
                dispatch_release(startSem);
                atomic_store(&delegate->stopped, true);
                [delegate release];
                if (out_err) *out_err = preview_dup_nsstring(@"timed out starting SCStream");
                return NULL;
            }
            dispatch_release(startSem);

            if (startErr) {
                NSString *msg = [startErr localizedDescription];
                [startErr release];
                atomic_store(&delegate->stopped, true);
                [delegate release];
                if (out_err) *out_err = preview_dup_nsstring(msg);
                return NULL;
            }

            return (void *)delegate;
        }
    }
    if (out_err) *out_err = preview_dup_nsstring(@"ScreenCaptureKit stream requires macOS 14+");
    return NULL;
}

void sable_preview_stream_stop(void *stream_handle) {
    if (!stream_handle) return;
    if (@available(macOS 14.0, *)) {
        @autoreleasepool {
            SablePreviewStreamDelegate *delegate = (SablePreviewStreamDelegate *)stream_handle;
            atomic_store(&delegate->stopped, true);
            if (delegate->stream) {
                dispatch_semaphore_t stopSem = dispatch_semaphore_create(0);
                [delegate->stream stopCaptureWithCompletionHandler:^(NSError *error) {
                    (void)error;
                    dispatch_semaphore_signal(stopSem);
                }];
                dispatch_semaphore_wait(stopSem, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC));
                dispatch_release(stopSem);
            }
            [delegate release];
        }
    }
}
