#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_WAYLAND
#include <gdk/gdkwayland.h>
#endif
#include <webkit2/webkit2.h>
#include <string.h>

#include "view.h"
#include "_cgo_export.h"

#define BRIDGE "wassap"

struct wd_view {
    uintptr_t id;
    char *origin;
    WebKitWebContext *context;
    WebKitUserContentManager *content;
    GtkWidget *web;
    GtkWidget *window; // only for sessions without a Wails window
    gboolean media_allowed[2]; // audio, video: granted for this session
};

// The overlay inside the Wails window, and where the content area starts.
static GtkWidget *overlay = NULL;
static int content_left = 0;

static gboolean run_posted(gpointer data) {
    goWdRun((uintptr_t)data);
    return G_SOURCE_REMOVE;
}

void wd_post(uintptr_t handle) {
    g_idle_add_full(G_PRIORITY_DEFAULT, run_posted, (gpointer)handle, NULL);
}

int wd_on_main_thread(void) { return g_main_context_is_owner(g_main_context_default()); }

static GtkWidget *find_named(GtkWidget *w, const char *name) {
    if (g_strcmp0(gtk_widget_get_name(w), name) == 0) return w;
    if (!GTK_IS_CONTAINER(w)) return NULL;
    GtkWidget *found = NULL;
    GList *children = gtk_container_get_children(GTK_CONTAINER(w));
    for (GList *l = children; l && !found; l = l->next) found = find_named(l->data, name);
    g_list_free(children);
    return found;
}

// Sizes that the window manager picked (tiled, full screen) or that are not on
// screen are not the user's, so they are not reported.
static void report_window(GtkWidget *top) {
    GdkWindow *gdk = gtk_widget_get_window(top);
    if (!gdk) return;
    GdkWindowState state = gdk_window_get_state(gdk);
    if (state & (GDK_WINDOW_STATE_WITHDRAWN | GDK_WINDOW_STATE_ICONIFIED | GDK_WINDOW_STATE_FULLSCREEN)) return;
    int maximised = (state & GDK_WINDOW_STATE_MAXIMIZED) != 0;
    if (!maximised && (state & GDK_WINDOW_STATE_TILED)) return;
    int width = 0, height = 0;
    gtk_window_get_size(GTK_WINDOW(top), &width, &height);
    goWdWindowChanged(width, height, maximised);
}

static gboolean on_window_event(GtkWidget *top, GdkEvent *event, gpointer data) {
    report_window(top);
    return FALSE;
}

// Wails has no API for extra web views, so its own view is moved from the
// "webview-box" container (window.go, NewWindow) into a GtkOverlay in the same
// place. Sessions become overlay children, which GTK lays out on every resize.
int wd_attach(int left) {
    content_left = left;
    if (overlay) return 1;

    GtkWidget *box = NULL;
    GList *tops = gtk_window_list_toplevels();
    for (GList *l = tops; l && !box; l = l->next) box = find_named(l->data, "webview-box");
    g_list_free(tops);
    if (!box || !GTK_IS_BOX(box)) return 0;

    GList *children = gtk_container_get_children(GTK_CONTAINER(box));
    GtkWidget *shell = children ? children->data : NULL;
    g_list_free(children);
    if (!shell || !gtk_widget_get_mapped(shell)) return 0;

    overlay = gtk_overlay_new();
    g_signal_connect(overlay, "destroy", G_CALLBACK(gtk_widget_destroyed), &overlay);
    g_object_ref(shell);
    gtk_container_remove(GTK_CONTAINER(box), shell);
    gtk_container_add(GTK_CONTAINER(overlay), shell);
    g_object_unref(shell);
    gtk_box_pack_start(GTK_BOX(box), overlay, TRUE, TRUE, 0);
    gtk_widget_show(overlay);
    gtk_widget_grab_focus(shell);

    GtkWidget *top = gtk_widget_get_toplevel(overlay);
    if (GTK_IS_WINDOW(top)) {
        g_signal_connect(top, "configure-event", G_CALLBACK(on_window_event), NULL);
        g_signal_connect(top, "window-state-event", G_CALLBACK(on_window_event), NULL);
        report_window(top);
    }
    return 1;
}

void wd_present(const char *token) {
    if (!overlay) return;
    GtkWidget *top = gtk_widget_get_toplevel(overlay);
    if (!GTK_IS_WINDOW(top)) return;
#ifdef GDK_WINDOWING_WAYLAND
    GdkDisplay *display = gtk_widget_get_display(top);
    if (token[0] && GDK_IS_WAYLAND_DISPLAY(display))
        gdk_wayland_display_set_startup_notification_id(display, token);
#endif
    gtk_window_present(GTK_WINDOW(top));
}

static gboolean same_origin(wd_view *v) {
    const char *uri = webkit_web_view_get_uri(WEBKIT_WEB_VIEW(v->web));
    size_t n = strlen(v->origin);
    return uri && strncmp(uri, v->origin, n) == 0 && (uri[n] == '\0' || uri[n] == '/');
}

static void on_message(WebKitUserContentManager *m, WebKitJavascriptResult *result, gpointer data) {
    wd_view *v = data;
    JSCValue *value = webkit_javascript_result_get_js_value(result);
    if (!same_origin(v) || !jsc_value_is_string(value)) return;
    char *text = jsc_value_to_string(value);
    goWdMessage(v->id, text);
    g_free(text);
}

static void on_load_changed(WebKitWebView *web, WebKitLoadEvent event, gpointer data) {
    wd_view *v = data;
    if (event == WEBKIT_LOAD_STARTED) goWdLoadStarted(v->id);
    if (event == WEBKIT_LOAD_FINISHED) goWdLoadFinished(v->id);
}

static gboolean on_load_failed(WebKitWebView *web, WebKitLoadEvent event, char *uri, GError *error, gpointer data) {
    wd_view *v = data;
    // Superseded navigations and navigations that became downloads are not failures.
    if (g_error_matches(error, WEBKIT_NETWORK_ERROR, WEBKIT_NETWORK_ERROR_CANCELLED) ||
        error->domain == WEBKIT_POLICY_ERROR)
        return FALSE;
    goWdLoadFailed(v->id, error->message);
    return FALSE;
}

static void on_terminated(WebKitWebView *web, WebKitWebProcessTerminationReason reason, gpointer data) {
    // Our own shutdown is not a crash.
    if (reason == WEBKIT_WEB_PROCESS_TERMINATED_BY_API) return;
    goWdCrashed(((wd_view *)data)->id);
}

// Links that ask for a new window open in the user's browser.
static GtkWidget *on_create(WebKitWebView *web, WebKitNavigationAction *action, gpointer data) {
    const char *uri = webkit_uri_request_get_uri(webkit_navigation_action_get_request(action));
    if (uri && (g_str_has_prefix(uri, "https://") || g_str_has_prefix(uri, "http://") ||
                g_str_has_prefix(uri, "mailto:"))) {
        GError *error = NULL;
        GtkWidget *top = gtk_widget_get_toplevel(GTK_WIDGET(web));
        if (!gtk_show_uri_on_window(GTK_WINDOW(top), uri, GDK_CURRENT_TIME, &error)) {
            g_warning("wassap: cannot open link: %s", error->message);
            g_error_free(error);
        }
    }
    return NULL;
}

typedef struct {
    GtkWidget *web; // weak: cleared if the session closes while the dialog is open
    wd_view *view;
    WebKitPermissionRequest *request;
    gboolean audio, video;
} media_prompt;

static void on_media_response(GtkDialog *dialog, int response, gpointer data) {
    media_prompt *p = data;
    if (p->web && response == GTK_RESPONSE_YES) {
        if (p->audio) p->view->media_allowed[0] = TRUE;
        if (p->video) p->view->media_allowed[1] = TRUE;
        webkit_permission_request_allow(p->request);
    } else {
        webkit_permission_request_deny(p->request);
    }
    if (p->web) g_object_remove_weak_pointer(G_OBJECT(p->web), (gpointer *)&p->web);
    g_object_unref(p->request);
    g_free(p);
    gtk_widget_destroy(GTK_WIDGET(dialog));
}

static gboolean on_permission(WebKitWebView *web, WebKitPermissionRequest *request, gpointer data) {
    wd_view *v = data;
    if (!same_origin(v)) return FALSE; // the default handler denies
    if (WEBKIT_IS_NOTIFICATION_PERMISSION_REQUEST(request)) {
        webkit_permission_request_allow(request);
        return TRUE;
    }
    if (!WEBKIT_IS_USER_MEDIA_PERMISSION_REQUEST(request)) return FALSE;

    WebKitUserMediaPermissionRequest *media = WEBKIT_USER_MEDIA_PERMISSION_REQUEST(request);
    gboolean audio = webkit_user_media_permission_is_for_audio_device(media);
    gboolean video = webkit_user_media_permission_is_for_video_device(media);
    if (!audio && !video) return FALSE; // screen capture is not offered
    if ((!audio || v->media_allowed[0]) && (!video || v->media_allowed[1])) {
        webkit_permission_request_allow(request);
        return TRUE;
    }

    media_prompt *p = g_new0(media_prompt, 1);
    p->web = GTK_WIDGET(web);
    p->view = v;
    p->request = g_object_ref(request);
    p->audio = audio;
    p->video = video;
    g_object_add_weak_pointer(G_OBJECT(web), (gpointer *)&p->web);
    GtkWidget *dialog = gtk_message_dialog_new(
        GTK_WINDOW(gtk_widget_get_toplevel(GTK_WIDGET(web))), GTK_DIALOG_MODAL,
        GTK_MESSAGE_QUESTION, GTK_BUTTONS_YES_NO, "Allow WhatsApp to use your %s?",
        audio && video ? "microphone and camera" : audio ? "microphone" : "camera");
    g_signal_connect(dialog, "response", G_CALLBACK(on_media_response), p);
    gtk_widget_show(dialog);
    return TRUE;
}

static void on_init_notifications(WebKitWebContext *context, gpointer data) {
    wd_view *v = data;
    GList *allowed = g_list_append(NULL, webkit_security_origin_new_for_uri(v->origin));
    webkit_web_context_initialize_notification_permissions(context, allowed, NULL);
    g_list_free_full(allowed, (GDestroyNotify)webkit_security_origin_unref);
}

// Save into the user's download folder without ever replacing a file.
static gboolean on_destination(WebKitDownload *download, char *suggested, gpointer data) {
    const char *dir = g_get_user_special_dir(G_USER_DIRECTORY_DOWNLOAD);
    if (!dir) dir = g_get_home_dir();
    char *name = g_path_get_basename(suggested && *suggested ? suggested : "download");
    if (g_strcmp0(name, ".") == 0 || g_strcmp0(name, "..") == 0 || g_strcmp0(name, "/") == 0) {
        g_free(name);
        name = g_strdup("download");
    }
    char *dot = strrchr(name, '.');
    if (dot == name) dot = NULL;
    char *stem = dot ? g_strndup(name, dot - name) : g_strdup(name);
    char *path = g_build_filename(dir, name, NULL);
    for (int i = 1; g_file_test(path, G_FILE_TEST_EXISTS); i++) {
        g_free(path);
        char *numbered = g_strdup_printf("%s (%d)%s", stem, i, dot ? dot : "");
        path = g_build_filename(dir, numbered, NULL);
        g_free(numbered);
    }
    char *uri = g_filename_to_uri(path, NULL, NULL);
    if (uri) webkit_download_set_destination(download, uri);
    g_free(uri);
    g_free(path);
    g_free(stem);
    g_free(name);
    return TRUE;
}

static void on_download(WebKitWebContext *context, WebKitDownload *download, gpointer data) {
    g_signal_connect(download, "decide-destination", G_CALLBACK(on_destination), NULL);
}

wd_view *wd_view_new(uintptr_t id, const char *data_dir, const char *cache_dir,
                     const char *cookie_file, const char *origin, const char *title) {
    wd_view *v = g_new0(wd_view, 1);
    v->id = id;
    v->origin = g_strdup(origin);

    WebKitWebsiteDataManager *storage = webkit_website_data_manager_new(
        "base-data-directory", data_dir, "base-cache-directory", cache_dir, NULL);
    v->context = webkit_web_context_new_with_website_data_manager(storage);
    g_object_unref(storage);
    webkit_cookie_manager_set_persistent_storage(
        webkit_web_context_get_cookie_manager(v->context), cookie_file, WEBKIT_COOKIE_PERSISTENT_STORAGE_SQLITE);
    g_signal_connect(v->context, "initialize-notification-permissions", G_CALLBACK(on_init_notifications), v);
    g_signal_connect(v->context, "download-started", G_CALLBACK(on_download), NULL);

    v->content = webkit_user_content_manager_new();
    g_signal_connect(v->content, "script-message-received::" BRIDGE, G_CALLBACK(on_message), v);
    webkit_user_content_manager_register_script_message_handler(v->content, BRIDGE);

    WebKitSettings *settings = webkit_settings_new_with_settings(
        "enable-media-stream", TRUE, "enable-webrtc", TRUE,
        "javascript-can-access-clipboard", TRUE, NULL);
    v->web = g_object_new(WEBKIT_TYPE_WEB_VIEW, "web-context", v->context,
                          "user-content-manager", v->content, "settings", settings, NULL);
    g_object_unref(settings);
    g_object_ref_sink(v->web);

    GdkRGBA background = {17 / 255.0, 27 / 255.0, 33 / 255.0, 1.0};
    webkit_web_view_set_background_color(WEBKIT_WEB_VIEW(v->web), &background);
    g_signal_connect(v->web, "load-changed", G_CALLBACK(on_load_changed), v);
    g_signal_connect(v->web, "load-failed", G_CALLBACK(on_load_failed), v);
    g_signal_connect(v->web, "web-process-terminated", G_CALLBACK(on_terminated), v);
    g_signal_connect(v->web, "create", G_CALLBACK(on_create), v);
    g_signal_connect(v->web, "permission-request", G_CALLBACK(on_permission), v);

    if (overlay) {
        gtk_widget_set_margin_start(v->web, content_left);
        gtk_overlay_add_overlay(GTK_OVERLAY(overlay), v->web);
    } else {
        v->window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
        gtk_window_set_title(GTK_WINDOW(v->window), title);
        gtk_window_set_default_size(GTK_WINDOW(v->window), 1180, 820);
        g_signal_connect(v->window, "delete-event", G_CALLBACK(gtk_widget_hide_on_delete), NULL);
        gtk_container_add(GTK_CONTAINER(v->window), v->web);
    }
    return v;
}

void wd_view_add_script(wd_view *v, const char *source) {
    WebKitUserScript *script = webkit_user_script_new(source, WEBKIT_USER_CONTENT_INJECT_TOP_FRAME,
                                                      WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, NULL, NULL);
    webkit_user_content_manager_add_script(v->content, script);
    webkit_user_script_unref(script);
}

void wd_view_load(wd_view *v, const char *uri) { webkit_web_view_load_uri(WEBKIT_WEB_VIEW(v->web), uri); }

void wd_view_eval(wd_view *v, const char *script) {
    webkit_web_view_evaluate_javascript(WEBKIT_WEB_VIEW(v->web), script, -1, NULL, NULL, NULL, NULL, NULL);
}

void wd_view_show(wd_view *v) {
    gtk_widget_show(v->web);
    if (v->window) gtk_window_present(GTK_WINDOW(v->window));
    gtk_widget_grab_focus(v->web);
}

void wd_view_hide(wd_view *v) { gtk_widget_hide(v->window ? v->window : v->web); }

void wd_view_focus(wd_view *v) { gtk_widget_grab_focus(v->web); }

void wd_view_destroy(wd_view *v) {
    g_signal_handlers_disconnect_by_data(v->web, v);
    g_signal_handlers_disconnect_by_data(v->content, v);
    g_signal_handlers_disconnect_by_data(v->context, v);
    gtk_widget_destroy(v->window ? v->window : v->web);
    g_object_unref(v->web);
    g_object_unref(v->content);
    g_object_unref(v->context);
    g_free(v->origin);
    g_free(v);
}

int wd_test_init(void) { return gtk_init_check(NULL, NULL); }
void wd_test_main(void) { gtk_main(); }
