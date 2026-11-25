//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <CoreGraphics/CoreGraphics.h>
#import <ImageIO/ImageIO.h>
#import <Vision/Vision.h>
#include <stdlib.h>
#include <string.h>
#include "vision_darwin.h"

static char *dup_nsstring(NSString *s) {
    if (!s) return NULL;
    const char *utf8 = [s UTF8String];
    if (!utf8) return NULL;
    size_t len = strlen(utf8);
    char *copy = (char *)malloc(len + 1);
    if (!copy) return NULL;
    memcpy(copy, utf8, len + 1);
    return copy;
}

int sable_vision_recognize_png(
    const unsigned char *png_bytes,
    size_t png_len,
    int has_region,
    double roi_x,
    double roi_y,
    double roi_w,
    double roi_h,
    char **out_json,
    int *out_width,
    int *out_height,
    char **out_err
) {
    if (out_json) *out_json = NULL;
    if (out_width) *out_width = 0;
    if (out_height) *out_height = 0;
    if (out_err) *out_err = NULL;

    if (!png_bytes || png_len == 0) {
        if (out_err) *out_err = dup_nsstring(@"empty PNG buffer");
        return 0;
    }

    @autoreleasepool {
        CFDataRef data = CFDataCreateWithBytesNoCopy(
            kCFAllocatorDefault,
            png_bytes,
            (CFIndex)png_len,
            kCFAllocatorNull
        );
        if (!data) {
            if (out_err) *out_err = dup_nsstring(@"failed to wrap PNG bytes");
            return 0;
        }

        CGImageSourceRef source = CGImageSourceCreateWithData(data, NULL);
        if (!source) {
            CFRelease(data);
            if (out_err) *out_err = dup_nsstring(@"CGImageSourceCreateWithData failed");
            return 0;
        }

        CGImageRef image = CGImageSourceCreateImageAtIndex(source, 0, NULL);
        CFRelease(source);
        CFRelease(data);

        if (!image) {
            if (out_err) *out_err = dup_nsstring(@"failed to decode PNG image");
            return 0;
        }

        size_t width = CGImageGetWidth(image);
        size_t height = CGImageGetHeight(image);
        if (out_width) *out_width = (int)width;
        if (out_height) *out_height = (int)height;

        VNRecognizeTextRequest *request = [[VNRecognizeTextRequest alloc] init];
        request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
        request.recognitionLanguages = @[@"zh-Hans", @"zh-Hant", @"en-US"];
        request.usesLanguageCorrection = YES;
        if (has_region) {
            request.regionOfInterest = CGRectMake(roi_x, roi_y, roi_w, roi_h);
        }

        VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:image options:@{}];
        NSError *performErr = nil;
        BOOL ok = [handler performRequests:@[request] error:&performErr];
        CGImageRelease(image);

        if (!ok) {
            NSString *msg = performErr ? [performErr localizedDescription] : @"VNImageRequestHandler performRequests failed";
            [handler release];
            [request release];
            if (out_err) *out_err = dup_nsstring(msg);
            return 0;
        }

        NSMutableArray *items = [NSMutableArray array];
        for (VNRecognizedTextObservation *obs in request.results) {
            NSArray<VNRecognizedText *> *candidates = [obs topCandidates:1];
            if (candidates.count == 0) continue;
            VNRecognizedText *top = candidates.firstObject;
            if (!top.string || top.string.length == 0) continue;
            CGRect box = obs.boundingBox;
            [items addObject:@{
                @"text": top.string,
                @"confidence": @((double)top.confidence),
                @"x": @(box.origin.x),
                @"y": @(box.origin.y),
                @"width": @(box.size.width),
                @"height": @(box.size.height),
            }];
        }

        [handler release];
        [request release];

        NSError *jsonErr = nil;
        NSData *jsonData = [NSJSONSerialization dataWithJSONObject:items options:0 error:&jsonErr];
        if (!jsonData) {
            NSString *msg = jsonErr ? [jsonErr localizedDescription] : @"failed to serialize OCR results";
            if (out_err) *out_err = dup_nsstring(msg);
            return 0;
        }

        char *buf = (char *)malloc(jsonData.length + 1);
        if (!buf) {
            if (out_err) *out_err = dup_nsstring(@"out of memory");
            return 0;
        }
        memcpy(buf, jsonData.bytes, jsonData.length);
        buf[jsonData.length] = '\0';
        if (out_json) *out_json = buf;
        return 1;
    }
}
