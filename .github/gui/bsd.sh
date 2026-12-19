#!/bin/sh
set -ex
uname -mrs
export GOTOOLCHAIN=local
case $(uname -s) in
    NetBSD)
        export PATH=/usr/pkg/bin:/usr/pkg/go127/bin:/usr/X11R7/bin:$PATH
        export PKG_CONFIG_PATH=/usr/pkg/lib/pkgconfig:/usr/X11R7/lib/pkgconfig
        python=python3.13 ;;
    OpenBSD)
        export PATH=/usr/local/bin:/usr/X11R6/bin:$PATH
        python=python3 ;;
esac
go version
pkg-config --modversion gl sdl2 harfbuzz freetype2 x11
fc-match monospace
rg --version
"$python" -c 'from PIL import Image,ImageGrab; print(Image.core.HAVE_XCB)'
target=$(go env GOOS)-$(go env GOARCH)
case "$target" in
    *-arm64) export QE_EMULATED=1 ;;
esac
export GOFLAGS=-trimpath
tests=0
go test ./cmd/qe -v -run '^Test(NativeFileOperations|Rename|Move|InlineRename|Duplicate|CopyDoesNotOverwrite|CommandNavigation|BinaryHeaderOpen|ContainingFolder|Workflow|DetachedLaunch)' || tests=$?
"$python" .github/gui/package.py "$target"
mkdir -p evidence
export DISPLAY=:77 LIBGL_ALWAYS_SOFTWARE=1 QE_X11_TESTS=1
Xvfb "$DISPLAY" -screen 0 1280x900x24 -nolisten tcp >evidence/xvfb.log 2>&1 &
display_pid=$!
trap 'kill "$display_pid" 2>/dev/null || true; cat evidence/*.log evidence/native/qe.log || true' EXIT
sleep 2
if command -v glxinfo >/dev/null; then glxinfo -B || true; fi
"$python" .github/gui/run.py "$target"
exit "$tests"
