Name:           bobo
Version:        %{?bobo_version}
Release:        1
Summary:        Reader-mode terminal browser using headless Chromium
License:        MIT
URL:            https://git.turetzky.org/ari/bobo
Source0:        bobo-files.tar.gz
BuildArch:      %{_target_cpu}
%global debug_package %{nil}
Recommends:     chromium

%description
bobo opens pages in reader mode in the terminal. JavaScript runs in
headless Chromium and Readability extracts the article.

%prep
%setup -q -c -T
tar -xzf %{SOURCE0} -C .

%build

%install
mkdir -p %{buildroot}
cp -a usr %{buildroot}/

%files
%attr(0755,root,root) /usr/bin/bobo
%attr(0644,root,root) /usr/share/man/man1/bobo.1.gz
%attr(0644,root,root) /usr/share/applications/bobo.desktop
%attr(0644,root,root) /usr/share/icons/hicolor/*/apps/bobo.png
%attr(0644,root,root) /usr/share/icons/hicolor/scalable/apps/bobo.svg
%attr(0644,root,root) /usr/share/doc/bobo/LICENSE
%attr(0644,root,root) /usr/share/doc/bobo/README

%changelog
* Fri Dec 11 2026 Ari Turetzky <ari@turetzky.org> - %{version}-1
- Initial RPM packaging

