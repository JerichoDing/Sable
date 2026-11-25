#ifndef SABLE_VISION_DARWIN_H
#define SABLE_VISION_DARWIN_H

#include <stddef.h>

// Recognizes text from an in-memory PNG buffer via Apple Vision (VNRecognizeTextRequest).
// Returns 1 on success (setting out_json, out_width, out_height) and 0 on failure (setting out_err).
// Caller owns *out_json and *out_err and must free() them when non-NULL.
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
);

#endif
