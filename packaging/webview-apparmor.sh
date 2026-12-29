#!/bin/sh
# DEB postinst and prerm. Let the distribution or local administrator's
# Bubblewrap policy take precedence. Only manage the link we installed.
set -e
profile=/usr/share/quack/quack-webview.apparmor
link=/etc/apparmor.d/quack-webview
if [ -e "$link" ] || [ -L "$link" ]; then
    [ "$(readlink "$link")" = "$profile" ] || exit 0
fi

case "$1" in
    configure)
        . /etc/os-release
        if [ "$ID:$VERSION_ID" = ubuntu:24.04 ] &&
           [ -e /etc/apparmor.d/abi/4.0 ] &&
           [ ! -e /etc/apparmor.d/bwrap ] &&
           [ ! -e /etc/apparmor.d/bwrap-userns-restrict ]; then
            [ -L "$link" ] || ln -s "$profile" "$link"
            if aa-enabled --quiet 2>/dev/null; then
                apparmor_parser -r -T "$link" || echo "Could not load the Quack WebView AppArmor profile" >&2
            fi
            exit 0
        fi
        # A distribution upgrade may have supplied its own profile.
        ;;
    remove) ;;
    *) exit 0 ;;
esac

if [ -L "$link" ]; then
    if aa-enabled --quiet 2>/dev/null; then
        apparmor_parser -R "$link" || true
    fi
    unlink "$link"
fi
