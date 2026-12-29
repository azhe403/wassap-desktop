#ifndef WASSAP_WEBKITGTK_VIEW_H
#define WASSAP_WEBKITGTK_VIEW_H

#include <stdint.h>

// wd_view is one WebKitWebView with its own WebKitWebContext and storage.
typedef struct wd_view wd_view;

// All functions except wd_post must run on the GTK main thread.

// wd_post schedules goWdRun(handle) on the GTK main loop. Any thread may call it.
void wd_post(uintptr_t handle);
int wd_on_main_thread(void);

// wd_attach inserts an overlay into the Wails window so sessions can be drawn
// over its content area. Returns 0 when the window does not exist yet.
int wd_attach(int left);
void wd_present(const char *token);

wd_view *wd_view_new(uintptr_t id, const char *data_dir, const char *cache_dir,
                     const char *cookie_file, const char *origin, const char *title);
void wd_view_add_script(wd_view *v, const char *source);
void wd_view_load(wd_view *v, const char *uri);
void wd_view_eval(wd_view *v, const char *script);
void wd_view_show(wd_view *v);
void wd_view_hide(wd_view *v);
void wd_view_focus(wd_view *v);
void wd_view_destroy(wd_view *v);

// wd_test_main initialises GTK and runs its main loop on the calling thread,
// for tests that have no Wails window. Returns 0 when there is no display.
int wd_test_init(void);
void wd_test_main(void);

#endif
