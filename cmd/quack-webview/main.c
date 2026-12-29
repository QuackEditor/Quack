// Linux WPE host. Only this process loads the optional WebKit runtime.
// The editor sends line commands on stdin and receives notifications on stdout.
// fd 3 contains two shared BGRA frames, leased until the editor's ack.
#include <dlfcn.h>
#include <gio/gio.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

// The WPE 2.0 ABI used by the pinned build. Opaque objects are owned by WPE.
// Resolve these here so building Quack doesn't require downloading the SDK.
#define API(F) \
 F(gpointer, wpe_display_headless_new, (void)) \
 F(gboolean, wpe_display_connect, (gpointer, GError **)) \
 F(gpointer, wpe_display_create_toplevel, (gpointer, guint)) \
 F(gpointer, wpe_view_get_toplevel, (gpointer)) \
 F(void, wpe_view_set_toplevel, (gpointer, gpointer)) \
 F(gboolean, wpe_toplevel_resize, (gpointer, int, int)) \
 F(void, wpe_view_set_visible, (gpointer, gboolean)) \
 F(void, wpe_view_focus_in, (gpointer)) \
 F(void, wpe_view_focus_out, (gpointer)) \
 F(void, wpe_view_event, (gpointer, gpointer)) \
 F(void, wpe_event_unref, (gpointer)) \
 F(gpointer, wpe_event_pointer_button_new, (int, gpointer, int, guint32, int, guint, double, double, guint)) \
 F(gpointer, wpe_event_pointer_move_new, (int, gpointer, int, guint32, int, double, double, double, double)) \
 F(gpointer, wpe_event_scroll_new, (gpointer, int, guint32, int, double, double, gboolean, gboolean, double, double)) \
 F(gpointer, wpe_event_keyboard_new, (int, gpointer, int, guint32, int, guint, guint)) \
 F(int, wpe_buffer_get_width, (gpointer)) \
 F(int, wpe_buffer_get_height, (gpointer)) \
 F(GBytes *, wpe_buffer_import_to_pixels, (gpointer, GError **)) \
 F(GType, webkit_web_view_get_type, (void)) \
 F(gpointer, webkit_network_session_new_ephemeral, (void)) \
 F(gpointer, webkit_web_view_get_wpe_view, (gpointer)) \
 F(const char *, webkit_web_view_get_uri, (gpointer)) \
 F(void, webkit_web_view_set_zoom_level, (gpointer, double)) \
 F(void, webkit_web_view_load_html, (gpointer, const char *, const char *)) \
 F(void, webkit_web_view_load_uri, (gpointer, const char *)) \
 F(gpointer, webkit_navigation_policy_decision_get_navigation_action, (gpointer)) \
 F(gpointer, webkit_navigation_action_get_request, (gpointer)) \
 F(const char *, webkit_uri_request_get_uri, (gpointer)) \
 F(void, webkit_policy_decision_ignore, (gpointer)) \
 F(void, webkit_download_cancel, (gpointer)) \
 F(void, webkit_web_view_reload, (gpointer)) \
 F(void, webkit_web_view_execute_editing_command, (gpointer, const char *)) \
 F(void, webkit_web_view_execute_editing_command_with_argument, (gpointer, const char *, const char *)) \
 F(void, webkit_web_view_evaluate_javascript, (gpointer, const char *, gssize, const char *, const char *, GCancellable *, GAsyncReadyCallback, gpointer)) \
 F(gpointer, webkit_web_view_evaluate_javascript_finish, (gpointer, GAsyncResult *, GError **)) \
 F(gpointer, webkit_web_view_get_user_content_manager, (gpointer)) \
 F(gboolean, webkit_user_content_manager_register_script_message_handler, (gpointer, const char *, const char *)) \
 F(gboolean, jsc_value_is_string, (gpointer)) \
 F(char *, jsc_value_to_string, (gpointer))
#define DECLARE(result, name, args) static result (*name) args;
API(DECLARE)

typedef struct {
    int id;
    gpointer web, view, top;
    gboolean visible, extension, focused;
    GBytes *pending;
    int width, height;
} Pane;

// A frame can outlive its sender. Keep the lease until ack even if the
// page closes or another tab becomes visible in the meantime.
typedef struct {
    guint8 *pixels;
    gboolean waiting;
    GQueue queued;
} Frame;

static Frame frames[2];
static GHashTable *panes;
static gsize capacity;
static gpointer display, session;

static void send_text(const char *kind, int id, const char *text) {
    char *encoded = g_base64_encode((const guchar *)text, strlen(text));
    printf("%s %d %s\n", kind, id, encoded);
    g_free(encoded);
}

// Limit navigation from inside the page as well as typed addresses. There
// is no external scheme handler, popup window, or project file bridge.
static gboolean decide_policy(gpointer web, gpointer decision, int type, Pane *p) {
    if (type == 0) { // WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION
        gpointer action = webkit_navigation_policy_decision_get_navigation_action(decision);
        gpointer request = webkit_navigation_action_get_request(action);
        const char *uri = webkit_uri_request_get_uri(request);
        if (uri && (!p->extension || !strcmp(uri, "about:blank")) && strlen(uri) <= 8192 &&
            (!strcmp(uri, "about:blank") || g_str_has_prefix(uri, "http://") || g_str_has_prefix(uri, "https://")))
            return FALSE;
    } else if (type != 1) { // Only block new windows. Leave responses to WebKit.
        return FALSE;
    }
    webkit_policy_decision_ignore(decision);
    return TRUE;
}

// WebKit would save files to the Downloads folder without asking.
static void refuse_download(gpointer from, gpointer download, gpointer data) {
    webkit_download_cancel(download);
}

static void uri_changed(gpointer web, GParamSpec *spec, Pane *p) {
    const char *uri = webkit_web_view_get_uri(web);
    if (uri && strlen(uri) < 8192)
        send_text("uri", p->id, uri);
}

static void copied(GObject *web, GAsyncResult *result, gpointer data) {
    gpointer value = webkit_web_view_evaluate_javascript_finish(web, result, NULL);
    if (!value) return;
    char *text = jsc_value_to_string(value);
    if (text && *text && strlen(text) <= 1024*1024)
        send_text("copy", GPOINTER_TO_INT(data), text);
    g_free(text);
    g_object_unref(value);
}

static void publish(Pane *p, const void *pixels, gsize size) {
    Frame *frame = &frames[p->id % 2];
    memcpy(frame->pixels, pixels, size);
    frame->waiting = TRUE;
    printf("frame %d %d %d\n", p->id, p->width, p->height);
}

static void rendered(gpointer view, gpointer buffer, Pane *p) {
    if (!p->visible) return;
    int w = wpe_buffer_get_width(buffer), h = wpe_buffer_get_height(buffer);
    if (w < 1 || h < 1 || (gsize)w * h > capacity / 4)
        g_error("WebView frame exceeds shared buffer");
    GError *error = NULL;
    GBytes *bytes = wpe_buffer_import_to_pixels(buffer, &error);
    if (!bytes) g_error("Cannot read WebView frame: %s", error->message);
    gsize size;
    const void *pixels = g_bytes_get_data(bytes, &size);
    if (size != (gsize)w * h * 4) g_error("Unexpected WPE pixel layout");
    p->width = w;
    p->height = h;
    Frame *frame = &frames[p->id % 2];
    if (!frame->waiting) {
        publish(p, pixels, size);
        return;
    }
    // The borrowed buffer expires after this callback. Coalesce late frames.
    if (!p->pending) g_queue_push_tail(&frame->queued, p);
    else g_bytes_unref(p->pending);
    p->pending = g_bytes_new(pixels, size);
}

static void terminated(gpointer web, int reason, Pane *p) {
    g_error("Web process terminated (%d)", reason);
}

static void page_message(gpointer manager, gpointer value, Pane *p) {
    if (!p->extension || !jsc_value_is_string(value)) return;
    char *text = jsc_value_to_string(value);
    if (text && *text && strlen(text) <= 64 * 1024)
        send_text("message", p->id, text);
    g_free(text);
}

// Headless WPE can focus a view asynchronously after it becomes visible.
// Only Quack knows which pane owns keyboard input.
static void focus_changed(gpointer view, GParamSpec *spec, Pane *p) {
    if (p->focused) return;
    gboolean focused;
    g_object_get(view, "has-focus", &focused, NULL);
    if (focused) wpe_view_focus_out(view);
}

// Only a packaged page gets a handler. Keep it out of the web browser's
// session and disallow remote resources, subframes, forms and navigation.
static void open_pane(Pane *p, int id, gboolean extension) {
    p->id = id;
    p->extension = extension;
    p->focused = FALSE;
    if (extension) {
        gpointer isolated = webkit_network_session_new_ephemeral();
        g_signal_connect(isolated, "download-started", G_CALLBACK(refuse_download), NULL);
        p->web = g_object_new(webkit_web_view_get_type(), "display", display,
                              "network-session", isolated, "default-content-security-policy",
                              "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; "
                              "img-src data:; font-src data:; base-uri 'none'; form-action 'none'", NULL);
        g_object_unref(isolated);
        gpointer manager = webkit_web_view_get_user_content_manager(p->web);
        g_signal_connect(manager, "script-message-received::quack", G_CALLBACK(page_message), p);
        if (!webkit_user_content_manager_register_script_message_handler(manager, "quack", NULL))
            g_error("Could not register the WebView message handler");
    } else {
        p->web = g_object_new(webkit_web_view_get_type(), "display", display,
                              "network-session", session, NULL);
    }
    p->view = webkit_web_view_get_wpe_view(p->web);
    p->top = wpe_view_get_toplevel(p->view);
    if (!p->top) {
        p->top = wpe_display_create_toplevel(display, 1);
        wpe_view_set_toplevel(p->view, p->top);
    }
    g_signal_connect(p->view, "notify::has-focus", G_CALLBACK(focus_changed), p);
    g_signal_connect(p->view, "buffer-rendered", G_CALLBACK(rendered), p);
    g_signal_connect(p->web, "decide-policy", G_CALLBACK(decide_policy), p);
    g_signal_connect(p->web, "notify::uri", G_CALLBACK(uri_changed), p);
    g_signal_connect(p->web, "web-process-terminated", G_CALLBACK(terminated), p);
}

static void dispatch(Pane *p, gpointer event) {
    if (!event) return;
    wpe_view_event(p->view, event);
    wpe_event_unref(event);
}

static void command(char *line) {
    int id, offset;
    char op[16];
    if (sscanf(line, "%d %15s %n", &id, op, &offset) != 2 || id < 0) return;
    Pane *p = g_hash_table_lookup(panes, GINT_TO_POINTER(id));
    char *arg = line + offset;
    // A close and reopen can race an old frame. Acknowledge the shared
    // slot even when the editor has already discarded its previous owner.
    if (!strcmp(op, "ack")) {
        Frame *frame = &frames[id % 2];
        frame->waiting = FALSE;
        p = g_queue_pop_head(&frame->queued);
        if (p) {
            publish(p, g_bytes_get_data(p->pending, NULL), g_bytes_get_size(p->pending));
            g_clear_pointer(&p->pending, g_bytes_unref);
        }
        return;
    }
    if (!strcmp(op, "size")) {
        int w, h, extension = 0;
        double zoom;
        if (sscanf(arg, "%d %d %lf %d", &w, &h, &zoom, &extension) < 3) return;
        if (!p) {
            p = g_new0(Pane, 1);
            g_hash_table_insert(panes, GINT_TO_POINTER(id), p);
            open_pane(p, id, extension);
        }
        p->visible = TRUE;
        // Keep the headless surface at 1:1. Fractional toplevel scale can
        // truncate the buffer and drop CSS borders during rasterization.
        webkit_web_view_set_zoom_level(p->web, zoom);
        wpe_toplevel_resize(p->top, w, h);
        wpe_view_set_visible(p->view, TRUE);
        return;
    }
    if (!p) return;
    gpointer v = p->view;
    guint32 now = g_get_monotonic_time() / 1000;
    if (!strcmp(op, "close") || !strcmp(op, "hide")) {
        p->visible = FALSE;
        if (p->pending) {
            g_queue_remove(&frames[id % 2].queued, p);
            g_clear_pointer(&p->pending, g_bytes_unref);
        }
        wpe_view_set_visible(v, FALSE);
        if (!strcmp(op, "hide")) return;
        if (p->extension)
            g_signal_handlers_disconnect_by_data(webkit_web_view_get_user_content_manager(p->web), p);
        g_signal_handlers_disconnect_by_data(v, p);
        g_signal_handlers_disconnect_by_data(p->web, p);
        g_clear_object(&p->web);
        g_hash_table_remove(panes, GINT_TO_POINTER(id));
    } else if (!strcmp(op, "focus")) {
        p->focused = atoi(arg) != 0;
        if (p->focused) wpe_view_focus_in(v);
        else wpe_view_focus_out(v);
    } else if (!strcmp(op, "message") && p->extension) {
        // Only interpolate base64. Neither page nor model text is executed.
        if (strspn(arg, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=") != strlen(arg)) return;
        char *script = g_strdup_printf("window.dispatchEvent(new CustomEvent('quack',{detail:'%s'}))", arg);
        webkit_web_view_evaluate_javascript(p->web, script, -1, NULL, NULL, NULL, NULL, NULL);
        g_free(script);
    } else if (!strcmp(op, "reload") && !p->extension) {
        webkit_web_view_reload(p->web);
    } else if (!strcmp(op, "edit")) {
        webkit_web_view_execute_editing_command(p->web, arg);
    } else if (!strcmp(op, "copy")) {
        const char *script = "(()=>{const e=document.activeElement;return e && typeof e.selectionStart==='number' ? "
                             "e.value.slice(e.selectionStart,e.selectionEnd) : String(getSelection())})()";
        webkit_web_view_evaluate_javascript(p->web, script, -1, "quack-copy", NULL, NULL, copied, GINT_TO_POINTER(id));
    } else if (!strcmp(op, "key")) {
        unsigned code, value, mods;
        if (sscanf(arg, "%u %u %u", &code, &value, &mods) != 3) return;
        dispatch(p, wpe_event_keyboard_new(7, v, 2, now, mods, code, value));
        dispatch(p, wpe_event_keyboard_new(8, v, 2, now, mods, code, value));
    } else if (!strcmp(op, "pointer")) {
        int type, mods, button, clicks;
        double x, y, dx, dy;
        if (sscanf(arg, "%d %d %d %d %lf %lf %lf %lf", &type, &mods, &button, &clicks, &x, &y, &dx, &dy) != 8) return;
        if (type == 6)
            dispatch(p, wpe_event_scroll_new(v, 0, now, mods, dx, dy, TRUE, FALSE, x, y));
        else if (type == 1 || type == 2)
            dispatch(p, wpe_event_pointer_button_new(type, v, 0, now, mods, button, x, y, clicks));
        else
            dispatch(p, wpe_event_pointer_move_new(type, v, 0, now, mods, x, y, 0, 0));
    } else {
        gsize n;
        guchar *data = g_base64_decode(arg, &n);
        if (!data) return;
        char *text = g_strndup((char *)data, n);
        if (!strcmp(op, "html")) webkit_web_view_load_html(p->web, text, NULL);
        if (!strcmp(op, "url") && !p->extension) webkit_web_view_load_uri(p->web, text);
        if (!strcmp(op, "text")) webkit_web_view_execute_editing_command_with_argument(p->web, "InsertText", text);
        g_free(text);
        g_free(data);
    }
}

static gboolean input(GIOChannel *in, GIOCondition condition, gpointer loop) {
    for (;;) {
        char *line = NULL;
        GIOStatus status = g_io_channel_read_line(in, &line, NULL, NULL, NULL);
        if (status == G_IO_STATUS_AGAIN) return TRUE;
        if (status != G_IO_STATUS_NORMAL) {
            g_main_loop_quit(loop);
            return FALSE;
        }
        command(g_strchomp(line));
        g_free(line);
    }
}

int main(int argc, char **argv) {
    if (argc != 2) return 1;
    struct stat st;
    if (fstat(3, &st) || st.st_size <= 0) return 1;
    capacity = st.st_size / 2;
    frames[0].pixels = mmap(NULL, st.st_size, PROT_WRITE, MAP_SHARED, 3, 0);
    if (frames[0].pixels == MAP_FAILED) return 1;
    frames[1].pixels = frames[0].pixels + capacity;
    close(3);
    panes = g_hash_table_new_full(g_direct_hash, g_direct_equal, NULL, g_free);
    setvbuf(stdout, NULL, _IOLBF, 0);
    void *lib = dlopen(argv[1], RTLD_NOW | RTLD_LOCAL);
    if (!lib) g_error("%s", dlerror());
#define LOAD(result, name, args) if (!(name = dlsym(lib, #name))) g_error("%s", dlerror());
    API(LOAD)
    GError *error = NULL;
    display = wpe_display_headless_new();
    if (!wpe_display_connect(display, &error)) g_error("%s", error->message);
    session = webkit_network_session_new_ephemeral();
    g_signal_connect(session, "download-started", G_CALLBACK(refuse_download), NULL);
    GMainLoop *loop = g_main_loop_new(NULL, FALSE);
    GIOChannel *in = g_io_channel_unix_new(STDIN_FILENO);
    g_io_channel_set_encoding(in, NULL, NULL);
    g_io_channel_set_flags(in, G_IO_FLAG_NONBLOCK, NULL);
    g_io_add_watch(in, G_IO_IN | G_IO_HUP | G_IO_ERR, input, loop);
    puts("ready");
    g_main_loop_run(loop);
    return 0;
}
