#!/bin/sh
# On upgrade, remove only the policy link created by earlier Quack DEBs.
set -e
link=/etc/apparmor.d/quack-webview
if [ "$1" = upgrade ] && [ -L "$link" ] &&
   [ "$(readlink "$link")" = /usr/share/quack/quack-webview.apparmor ]; then
    if aa-enabled --quiet 2>/dev/null; then
        apparmor_parser -R "$link" || true
    fi
    unlink "$link"
fi
