//go:build linux && !nokf6

#include "kf6.h"

#include <QBoxLayout>
#include <QCoreApplication>
#include <QIcon>
#include <QMenu>
#include <QObject>
#include <QPixmap>
#include <QPoint>
#include <QString>
#include <QWidget>
#include <QtLogging>

#include <KAboutApplicationDialog>
#include <KAboutData>
#include <KActionMenu>
#include <KColorSchemeManager>
#include <KColorSchemeMenu>
#include <KCrash>
#include <KDBusService>
#include <KIconTheme>
#include <KMessageWidget>
#include <KNotification>
#include <KStatusNotifierItem>
#include <KStyleManager>

static QtMessageHandler prevMessageHandler = nullptr;

static void tenebraefyQtMessageHandler(QtMsgType type, const QMessageLogContext &ctx, const QString &msg) {
    // Qt's Wayland QPA plugin emits this harmless warning whenever internal Qt
    // widgets (such as QDockWidget, QHeaderView, or QSplitter) call grabMouse
    // on a non-popup window. Forward everything else unchanged.
    if (type == QtWarningMsg &&
        msg.contains(QStringLiteral("This plugin supports grabbing the mouse only for popup windows"))) {
        return;
    }
    if (prevMessageHandler) {
        prevMessageHandler(type, ctx, msg);
    }
}

void kf6_init_theme(void) {
    KIconTheme::initTheme();
}

void kf6_init_style(void) {
    if (!prevMessageHandler) {
        prevMessageHandler = qInstallMessageHandler(tenebraefyQtMessageHandler);
    }
    KStyleManager::initStyle();
}

void kf6_init_about(const char *component, const char *display_name,
                    const char *version, const char *summary,
                    const char *homepage, const char *org_domain) {
    KAboutData about(
        QString::fromUtf8(component),
        QString::fromUtf8(display_name),
        QString::fromUtf8(version),
        QString::fromUtf8(summary),
        KAboutLicense::GPL_V3,
        QStringLiteral("© Tenebraefy Contributors"),
        QString(),
        QString::fromUtf8(homepage)
    );
    about.addComponent(
        QStringLiteral("go-librespot"),
        QStringLiteral("In-process Spotify Connect playback engine and audio streaming"),
        QStringLiteral("0.10.8 (patched)"),
        QStringLiteral("https://github.com/devgianlu/go-librespot"),
        KAboutLicense::GPL_V3
    );
    about.addComponent(
        QStringLiteral("MIQT"),
        QStringLiteral("Go bindings for Qt 6 Widgets"),
        QStringLiteral("0.15.0"),
        QStringLiteral("https://github.com/mappu/miqt"),
        KAboutLicense::MIT
    );
    about.addComponent(
        QStringLiteral("golang.org/x/sync"),
        QStringLiteral("Singleflight request deduplication"),
        QString(),
        QStringLiteral("https://pkg.go.dev/golang.org/x/sync"),
        KAboutLicense::BSD_3_Clause
    );
    about.addComponent(
        QStringLiteral("LRCLIB"),
        QStringLiteral("Open synced and plain lyrics fallback service"),
        QString(),
        QStringLiteral("https://lrclib.net"),
        KAboutLicense::MIT
    );
    about.setOrganizationDomain(QByteArray(org_domain));
    about.setDesktopFileName(QString::fromUtf8(component));
    KAboutData::setApplicationData(about);
    KCrash::initialize();
}

void *kf6_dbus_service_new(uintptr_t handle) {
    auto *svc = new KDBusService(KDBusService::Unique, QCoreApplication::instance());
    QObject::connect(svc, &KDBusService::activateRequested, svc,
                     [handle](const QStringList &, const QString &) {
                         goKF6DBusActivate(handle);
                     });
    return svc;
}

void kf6_add_color_scheme_menu(void *qmenu_ptr, void *parent_qobj_ptr) {
    auto *menu = static_cast<QMenu *>(qmenu_ptr);
    auto *parent = static_cast<QObject *>(parent_qobj_ptr);
    if (!menu) {
        return;
    }
    KActionMenu *schemeMenu = KColorSchemeMenu::createMenu(KColorSchemeManager::instance(), parent);
    if (schemeMenu) {
        menu->addAction(schemeMenu);
    }
}

void kf6_show_about_dialog(void *parent_qwidget_ptr) {
    auto *parent = static_cast<QWidget *>(parent_qwidget_ptr);
    auto *dlg = new KAboutApplicationDialog(KAboutData::applicationData(), parent);
    dlg->setAttribute(Qt::WA_DeleteOnClose);
    dlg->show();
}

void kf6_notify(const char *event_id, const char *title, const char *text,
                const char *icon_name, const unsigned char *png_data, int png_len) {
    // Use KNotification::DefaultEvent so standard KDE event IDs ("notification",
    // "warning", "error", "catastrophe") resolve against plasma_workspace.notifyrc
    // without requiring a separate tenebraefy.notifyrc installed on disk.
    auto *notif = new KNotification(QString::fromUtf8(event_id),
                                    KNotification::CloseOnTimeout | KNotification::DefaultEvent);
    notif->setTitle(QString::fromUtf8(title));
    notif->setText(QString::fromUtf8(text));
    if (png_data != nullptr && png_len > 0) {
        QPixmap pix;
        if (pix.loadFromData(png_data, static_cast<uint>(png_len))) {
            notif->setPixmap(pix);
        } else if (icon_name != nullptr && icon_name[0] != '\0') {
            notif->setIconName(QString::fromUtf8(icon_name));
        }
    } else if (icon_name != nullptr && icon_name[0] != '\0') {
        notif->setIconName(QString::fromUtf8(icon_name));
    }
    notif->sendEvent();
}

void *kf6_message_widget_new(void *parent_qwidget_ptr, void *qboxlayout_ptr, int insert_index) {
    auto *parent = static_cast<QWidget *>(parent_qwidget_ptr);
    auto *layout = static_cast<QBoxLayout *>(qboxlayout_ptr);
    auto *msg = new KMessageWidget(parent);
    msg->setCloseButtonVisible(true);
    msg->setWordWrap(true);
    msg->hide();
    if (layout) {
        if (insert_index >= 0) {
            layout->insertWidget(insert_index, msg);
        } else {
            layout->addWidget(msg);
        }
    }
    return msg;
}

void kf6_message_widget_show(void *widget_ptr, int msg_type, const char *text) {
    auto *msg = static_cast<KMessageWidget *>(widget_ptr);
    if (!msg) {
        return;
    }
    KMessageWidget::MessageType t = KMessageWidget::Information;
    switch (msg_type) {
    case 0:
        t = KMessageWidget::Positive;
        break;
    case 1:
        t = KMessageWidget::Information;
        break;
    case 2:
        t = KMessageWidget::Warning;
        break;
    case 3:
        t = KMessageWidget::Error;
        break;
    }
    msg->setMessageType(t);
    msg->setText(QString::fromUtf8(text));
    msg->animatedShow();
}

void kf6_message_widget_hide(void *widget_ptr) {
    auto *msg = static_cast<KMessageWidget *>(widget_ptr);
    if (msg && msg->isVisible()) {
        msg->animatedHide();
    }
}

void *kf6_sni_new(const char *id, void *parent_qobj_ptr, void *qicon_ptr,
                  void *qmenu_ptr, uintptr_t handle) {
    auto *parent = static_cast<QObject *>(parent_qobj_ptr);
    auto *icon = static_cast<QIcon *>(qicon_ptr);
    auto *menu = static_cast<QMenu *>(qmenu_ptr);

    auto *sni = new KStatusNotifierItem(QString::fromUtf8(id), parent);
    sni->setCategory(KStatusNotifierItem::ApplicationStatus);
    sni->setStatus(KStatusNotifierItem::Active);
    sni->setStandardActionsEnabled(false);
    if (icon) {
        sni->setIconByPixmap(*icon);
        sni->setToolTip(*icon, QStringLiteral("Tenebraefy"), QString());
    }
    if (menu) {
        sni->setContextMenu(menu);
    }

    QObject::connect(sni, &KStatusNotifierItem::activateRequested, sni,
                     [handle](bool, const QPoint &) {
                         goKF6SNIActivate(handle);
                     });
    QObject::connect(sni, &KStatusNotifierItem::secondaryActivateRequested, sni,
                     [handle](const QPoint &) {
                         goKF6SNISecondaryActivate(handle);
                     });
    QObject::connect(sni, &KStatusNotifierItem::scrollRequested, sni,
                     [handle](int delta, Qt::Orientation orientation) {
                         goKF6SNIScroll(handle, delta, orientation == Qt::Vertical);
                     });
    return sni;
}

void kf6_sni_set_status(void *sni_ptr, int status) {
    auto *sni = static_cast<KStatusNotifierItem *>(sni_ptr);
    if (!sni) {
        return;
    }
    switch (status) {
    case 0:
        sni->setStatus(KStatusNotifierItem::Passive);
        break;
    case 2:
        sni->setStatus(KStatusNotifierItem::NeedsAttention);
        break;
    default:
        sni->setStatus(KStatusNotifierItem::Active);
        break;
    }
}

void kf6_sni_set_tooltip(void *sni_ptr, void *qicon_ptr, const char *title, const char *subtitle) {
    auto *sni = static_cast<KStatusNotifierItem *>(sni_ptr);
    if (!sni) {
        return;
    }
    auto *icon = static_cast<QIcon *>(qicon_ptr);
    if (icon) {
        sni->setToolTip(*icon, QString::fromUtf8(title), QString::fromUtf8(subtitle));
    } else {
        sni->setToolTipTitle(QString::fromUtf8(title));
        sni->setToolTipSubTitle(QString::fromUtf8(subtitle));
    }
}

void kf6_sni_delete(void *sni_ptr) {
    auto *sni = static_cast<KStatusNotifierItem *>(sni_ptr);
    delete sni;
}
