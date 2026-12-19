#!/bin/sh
set -eu
uname -mrs
export DISPLAY=:77 LIBGL_ALWAYS_SOFTWARE=1
Xvfb "$DISPLAY" -screen 0 1280x900x24 -nolisten tcp > /tmp/xvfb.log 2>&1 &
display_pid=$!
trap 'kill "$display_pid" 2>/dev/null || true' EXIT
if [ ! -d dist ]; then
    python3 .github/gui/package.py freebsd-amd64
fi
python3 .github/gui/run.py freebsd-amd64
