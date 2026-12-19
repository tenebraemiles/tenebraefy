%global debug_package %{nil}

Name:           tenebraefy
Version:        %{_version}
Release:        1%{?dist}
Summary:        Native KDE Frameworks 6 / Qt 6 Spotify client written in Go
License:        GPL-3.0-or-later
URL:            https://github.com/tenebraemiles/tenebraefy
Source0:        %{name}-%{version}.tar.gz

BuildRequires:  gcc-c++
BuildRequires:  pkgconfig
BuildRequires:  qt6-qtbase-devel
BuildRequires:  kf6-kcoreaddons-devel
BuildRequires:  kf6-kiconthemes-devel
BuildRequires:  kf6-kcolorscheme-devel
BuildRequires:  kf6-kconfig-devel
BuildRequires:  kf6-kconfigwidgets-devel
BuildRequires:  kf6-knotifications-devel
BuildRequires:  kf6-kstatusnotifieritem-devel
BuildRequires:  kf6-kwidgetsaddons-devel
BuildRequires:  kf6-kxmlgui-devel
BuildRequires:  kf6-kdbusaddons-devel
BuildRequires:  kf6-kcrash-devel
BuildRequires:  alsa-lib-devel
BuildRequires:  flac-devel
BuildRequires:  libogg-devel
BuildRequires:  libvorbis-devel
BuildRequires:  mpg123-devel

Recommends:     pipewire-pulseaudio
Recommends:     plasma-breeze
Recommends:     breeze-icon-theme

%description
Tenebraefy is a native KDE Frameworks 6 / Qt 6 Spotify client written in Go,
with in-process go-librespot playback, MPRIS2, Spotify Connect, synced lyrics,
and native KDE Plasma integration.

%prep
%autosetup -n %{name}-%{version}

%build
export CGO_ENABLED=1
go build -buildvcs=false -trimpath -ldflags "-s -w -X main.version=%{version}" -o tenebraefy ./cmd/tenebraefy

%install
install -Dm755 tenebraefy %{buildroot}%{_bindir}/tenebraefy
install -Dm644 packaging/tenebraefy.desktop %{buildroot}%{_datadir}/applications/tenebraefy.desktop
install -Dm644 assets/tenebraefy.svg %{buildroot}%{_datadir}/icons/hicolor/scalable/apps/tenebraefy.svg
for size in 16 22 24 32 48 64 128 256; do
  install -Dm644 assets/icons/${size}.png %{buildroot}%{_datadir}/icons/hicolor/${size}x${size}/apps/tenebraefy.png
done
install -Dm644 LICENSE %{buildroot}%{_licensedir}/%{name}/LICENSE

%files
%license LICENSE
%{_bindir}/tenebraefy
%{_datadir}/applications/tenebraefy.desktop
%{_datadir}/icons/hicolor/scalable/apps/tenebraefy.svg
%{_datadir}/icons/hicolor/*/apps/tenebraefy.png

%changelog
* Fri Dec 18 2026 tenebraemiles <tenebraemiles@users.noreply.github.com> - 0.1.0-1
- Initial 0.1.0 release
