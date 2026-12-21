#!/bin/sh
# Linux releases and distributions without SDL3 use the same static build.
set -eu
version=3.4.22
digest=57f2e10625fcc9190e3393d1c28dc9162e86c72414c50fff679d3e3c3519c349
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
curl -fsSL --retry 3 "https://codeload.github.com/libsdl-org/SDL/tar.gz/refs/tags/release-$version" -o "$work/SDL.tar.gz"
echo "$digest  $work/SDL.tar.gz" | sha256sum -c -
tar xf "$work/SDL.tar.gz" -C "$work"
cmake -S "$work/SDL-release-$version" -B "$work/build" \
    -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$PWD/.sdl3" -DCMAKE_INSTALL_LIBDIR=lib \
    -DSDL_SHARED=OFF -DSDL_STATIC=ON -DSDL_RPATH=OFF -DSDL_TEST_LIBRARY=OFF \
    -DSDL_AUDIO=OFF -DSDL_CAMERA=OFF -DSDL_JOYSTICK=OFF -DSDL_HAPTIC=OFF -DSDL_SENSOR=OFF \
    -DSDL_GPU=OFF -DSDL_RENDER=OFF -DSDL_VULKAN=OFF -DSDL_KMSDRM=OFF
cmake --build "$work/build" --parallel "${CMAKE_BUILD_PARALLEL_LEVEL:-4}" --target install
