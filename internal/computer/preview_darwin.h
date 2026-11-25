#ifndef SABLE_PREVIEW_DARWIN_H
#define SABLE_PREVIEW_DARWIN_H

#include <stdint.h>
#include <stddef.h>

// Sable app Screen Recording permission only (NEVER Accessibility).
int sable_screen_recording_preflight(void);
int sable_screen_recording_request(void);

// Current NSBundle identity (caller must free returned strings if non-NULL).
void sable_bundle_info(char **out_bundle_id, char **out_bundle_path);

// Checks whether a CGWindowID is still known to WindowServer.
int sable_window_alive(uint32_t window_id);

// ScreenCaptureKit 10fps / maxDimension SCStream lifecycle (macOS 14+).
// Returns opaque handle on success, or NULL on failure (setting *out_err).
void *sable_preview_stream_start(
    uint64_t handle_id,
    uint32_t window_id,
    int max_dimension,
    int fps,
    char **out_err
);
void sable_preview_stream_stop(void *stream_handle);

// Go callbacks implemented via //export in preview_darwin.go.
extern void sablePreviewOnFrame(uint64_t handle_id, void *rgba_ptr, int width, int height);
extern void sablePreviewOnError(uint64_t handle_id, char *err_msg);

#endif
