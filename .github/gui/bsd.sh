#!/bin/sh
set -ex
uname -mrs
export GOTOOLCHAIN=local
case $(uname -s) in
    FreeBSD)
        export PATH=/usr/local/go127/bin:/usr/local/bin:$PATH
        python=python3 ;;
    NetBSD)
        export PATH=/usr/pkg/bin:/usr/pkg/go127/bin:/usr/X11R7/bin:$PATH
        export PKG_CONFIG_PATH=/usr/pkg/lib/pkgconfig:/usr/X11R7/lib/pkgconfig
        python=python3.13 ;;
    OpenBSD)
        export PATH=/usr/local/bin:/usr/X11R6/bin:$PATH
        python=python3 ;;
esac
target=$(go env GOOS)-$(go env GOARCH)
case "$target" in
    *-arm64) export QUACK_EMULATED=1 ;;
esac
export GOFLAGS=-trimpath GOCACHE="$PWD/.go-cache"
if [ "$1" = build ]; then
    go version
    if [ "$(uname -s)" = NetBSD ]; then
        if [ ! -f .sdl3/lib/libSDL3.so.0 ]; then
            sh scripts/build-sdl3.sh
        fi
        export PKG_CONFIG_PATH="$PWD/.sdl3/lib/pkgconfig:$PKG_CONFIG_PATH"
    fi
    pkg-config --modversion gl sdl3 harfbuzz freetype2 x11
    fc-match monospace
    rg --version
    if [ "$(uname -s)" = OpenBSD ]; then
        # The guest disk cannot hold the Go cache, linker output and
        # staged binaries at once. Only dist/ is needed after packaging.
        mkdir stage
        export GOTMPDIR="$PWD/stage"
        mount_mfs -s 512M swap "$GOTMPDIR"
        trap 'umount "$GOTMPDIR"' EXIT
    fi
    "$python" .github/gui/package.py "$target"
    exit 0
fi
test "$1" = desktop
# CI has already collected the build cache. OpenBSD needs this space
# to extract a second copy of the packaged binaries for desktop tests.
if [ "$(uname -s)" = OpenBSD ]; then
    go clean -cache
fi
"$python" -c 'from PIL import Image,ImageGrab; print(Image.core.HAVE_XCB)'
mkdir -p evidence
# Keep the display alive between glxinfo, Quack and the restart check.
# SDL's offscreen fallback can draw a frame without creating an X11 window.
export DISPLAY=:77 SDL_VIDEO_DRIVER=x11 LIBGL_ALWAYS_SOFTWARE=1 QUACK_X11_TESTS=1
Xvfb "$DISPLAY" -screen 0 1280x900x24 -noreset -nolisten tcp >evidence/xvfb.log 2>&1 &
display_pid=$!
trap 'kill "$display_pid" 2>/dev/null || true; cat evidence/*.log evidence/native/quack.log || true' EXIT
attempts=0
until xdotool getdisplaygeometry 2>/dev/null; do
    kill -0 "$display_pid"
    attempts=$((attempts + 1))
    test "$attempts" -lt 15
    sleep 1
done
if command -v glxinfo >/dev/null; then glxinfo -B || true; fi
"$python" .github/gui/run.py "$target"
