#ifndef TENEBRAEFY_KF6_H
#define TENEBRAEFY_KF6_H

#include <stdbool.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// Application & KDE Plasma bootstrap.
void kf6_init_theme(void);
void kf6_init_style(void);
void kf6_init_about(const char *component, const char *display_name,
                    const char *version, const char *summary,
                    const char *homepage, const char *org_domain);

// Single-instance KDBusService. Returns opaque KDBusService* (owned by QCoreApplication).
void *kf6_dbus_service_new(uintptr_t handle);

// Color scheme menu (KColorSchemeManager + KColorSchemeMenu) added directly to a QMenu*.
void kf6_add_color_scheme_menu(void *qmenu_ptr, void *parent_qobj_ptr);

// Native KDE KAboutApplicationDialog.
void kf6_show_about_dialog(void *parent_qwidget_ptr);

// Native KDE KNotification (png_data optional; falls back to icon_name).
void kf6_notify(const char *event_id, const char *title, const char *text,
                const char *icon_name, const unsigned char *png_data, int png_len);

// KMessageWidget inline animated notification banner.
// msg_type: 0=Positive, 1=Information, 2=Warning, 3=Error
void *kf6_message_widget_new(void *parent_qwidget_ptr, void *qboxlayout_ptr, int insert_index);
void kf6_message_widget_show(void *widget_ptr, int msg_type, const char *text);
void kf6_message_widget_hide(void *widget_ptr);

// KStatusNotifierItem native Plasma tray icon.
void *kf6_sni_new(const char *id, void *parent_qobj_ptr, void *qicon_ptr,
                  void *qmenu_ptr, uintptr_t handle);
void kf6_sni_set_status(void *sni_ptr, int status); // 0=Passive, 1=Active, 2=NeedsAttention
void kf6_sni_set_tooltip(void *sni_ptr, void *qicon_ptr, const char *title, const char *subtitle);
void kf6_sni_delete(void *sni_ptr);

// Callbacks implemented in Go.
extern void goKF6DBusActivate(uintptr_t handle);
extern void goKF6SNIActivate(uintptr_t handle);
extern void goKF6SNISecondaryActivate(uintptr_t handle);
extern void goKF6SNIScroll(uintptr_t handle, int delta, bool vertical);

#ifdef __cplusplus
}
#endif

#endif
