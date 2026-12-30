#!/bin/sh
# Pin the shared library used in the Linux and NetBSD archives.
set -eu
version=3.4.22
digest=57f2e10625fcc9190e3393d1c28dc9162e86c72414c50fff679d3e3c3519c349
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
curl -fsSL --retry 3 "https://codeload.github.com/libsdl-org/SDL/tar.gz/refs/tags/release-$version" -o "$work/SDL.tar.gz"
if [ "$(cmake -E sha256sum "$work/SDL.tar.gz" | cut -d ' ' -f1)" != "$digest" ]; then
    echo "SDL $version checksum mismatch" >&2
    exit 1
fi
tar xf "$work/SDL.tar.gz" -C "$work"
if [ "$(uname -s)" = Linux ]; then
    patch -d "$work/SDL-release-$version" -p1 < "$(dirname "$0")/sdl3-x11.patch"
fi
if [ "$(uname -s)" = NetBSD ]; then
    # The NetBSD 11 binary package disables OpenGL. Use GLX from the X sets.
    set -- -DCMAKE_MAKE_PROGRAM=/usr/pkg/bin/gmake -DCMAKE_PREFIX_PATH=/usr/X11R7 \
        -DCMAKE_INSTALL_RPATH=/usr/X11R7/lib \
        -DCMAKE_C_FLAGS=-I/usr/X11R7/include -DCMAKE_DISABLE_PRECOMPILE_HEADERS=ON \
        -DSDL_DEPS_SHARED=OFF -DSDL_WAYLAND=OFF -DSDL_X11_XTEST=OFF \
        -DSDL_OPENGL=ON -DSDL_OPENGLES=OFF -DSDL_HIDAPI=OFF -DSDL_FRIBIDI=OFF -DSDL_LIBTHAI=OFF
fi
cmake -S "$work/SDL-release-$version" -B "$work/build" \
    -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$PWD/.sdl3" -DCMAKE_INSTALL_LIBDIR=lib \
    -DSDL_SHARED=ON -DSDL_STATIC=OFF -DSDL_RPATH=OFF -DSDL_TEST_LIBRARY=OFF \
    -DSDL_AUDIO=ON -DSDL_CAMERA=OFF -DSDL_JOYSTICK=OFF -DSDL_HAPTIC=OFF -DSDL_SENSOR=OFF \
    -DSDL_GPU=OFF -DSDL_RENDER=OFF -DSDL_VULKAN=OFF -DSDL_KMSDRM=OFF "$@"
grep -q '^#define SDL_VIDEO_OPENGL_GLX 1' "$work/build/include-config-release/build_config/SDL_build_config.h"
cmake --build "$work/build" --parallel "${CMAKE_BUILD_PARALLEL_LEVEL:-4}" --target install
test -f .sdl3/lib/libSDL3.so.0
# Older checkouts installed a static archive in the same prefix.
rm -f .sdl3/lib/libSDL3.a
