#include <stdint.h>
#include <stdlib.h>
int pilot_desktop_permissions(void);
int pilot_desktop_request(int input);
char *pilot_desktop_state(void);
typedef struct PilotDesktopCancel PilotDesktopCancel;
PilotDesktopCancel *pilot_desktop_cancel_new(void);
void pilot_desktop_cancel_set(PilotDesktopCancel *token);
uint64_t pilot_desktop_display_signature(void);
uint32_t pilot_desktop_front_window(void);
int pilot_desktop_capture(int window, uint32_t id, PilotDesktopCancel *token, unsigned char **bytes, size_t *length, int *width, int *height);
uint32_t pilot_desktop_window_at(double x, double y);
int pilot_desktop_mouse(int type, int button, int count, double x, double y);
int pilot_desktop_key(uint16_t code, int down, int modifiers);
int pilot_desktop_text(const uint16_t *text, size_t length, int down);
int pilot_desktop_scroll(int x, int y);
int pilot_desktop_focus(uint32_t window);

int pilot_desktop_input_held(void);
