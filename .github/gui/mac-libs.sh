#!/bin/bash
# Some Intel runners have no Homebrew bottles. Build the same four libraries
# on both chip families without pulling in a copy of the Homebrew runtime.
set -euo pipefail
prefix=$PWD/.mac-deps
mkdir -p "$prefix/licenses"
export PKG_CONFIG_PATH="$prefix/lib/pkgconfig"
build() {
  local repo=$1 tag=$2 digest=$3 notice=$4 src="$RUNNER_TEMP/$2"
  shift 4
  mkdir -p "$src"
  curl -fsSL --retry 3 "https://codeload.github.com/$repo/tar.gz/refs/tags/$tag" -o "$src.tar.gz"
  echo "$digest  $src.tar.gz" | shasum -a 256 -c -
  tar -xf "$src.tar.gz" -C "$src" --strip-components=1
  cp "$src/$notice" "$prefix/licenses/${repo##*/}.txt"
  cmake -S "$src" -B "$src/build" -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_INSTALL_PREFIX="$prefix" -DCMAKE_PREFIX_PATH="$prefix" \
    -DCMAKE_INSTALL_NAME_DIR=@executable_path/../Frameworks \
    -DCMAKE_IGNORE_PREFIX_PATH="/usr/local;/opt/homebrew" \
    -DBUILD_SHARED_LIBS=ON "$@"
  cmake --build "$src/build" -j 3 --target install
}
build libsdl-org/SDL release-3.4.22 57f2e10625fcc9190e3393d1c28dc9162e86c72414c50fff679d3e3c3519c349 LICENSE.txt \
  -DSDL_STATIC=OFF -DSDL_TEST_LIBRARY=OFF
build pnggroup/libpng v1.6.54 ba7efce137409079989df4667706c339bebfbb10e9f413474718012a13c8cd4c LICENSE \
  -DPNG_STATIC=OFF -DPNG_FRAMEWORK=OFF -DPNG_TESTS=OFF -DPNG_TOOLS=OFF
build freetype/freetype VER-2-14-1 44bd69d1f0750603410cfd4f26f1c5523c5a3a087a2dfa8639b757dc7c6677be docs/FTL.TXT \
  -DFT_DISABLE_HARFBUZZ=ON -DFT_DISABLE_BROTLI=ON -DFT_DISABLE_BZIP2=ON -DFT_REQUIRE_PNG=ON
build harfbuzz/harfbuzz 12.3.2 3ca6621821e19266710ec1a0cb6146fdc832a75828f7c55fea5502c2a810c3c8 COPYING \
  -DHB_HAVE_FREETYPE=ON -DHB_BUILD_SUBSET=OFF
