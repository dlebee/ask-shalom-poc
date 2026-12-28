#!/bin/sh
# Builds whisper.cpp's server as one file that needs nothing installed, for the app bundle. Kept in
# build/darwin/voice (not in git), so it is built once per version. Needs cmake and Xcode's tools.
# 1.9.6 was the latest release on 2026-12-28; bump the version and the checksum together.
set -eu
V=1.9.6
SHA=7ab15dc88022d2425ad94dcffd8abbf1b6d7018089b4e48d6b40780738e0b445
out="$(cd "$(dirname "$0")" && pwd)/voice"
[ "$(cat "$out/version" 2>/dev/null)" = "$V-$(uname -m)" ] && exit 0
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
curl -fsSL -o "$t/src.tgz" "https://github.com/ggml-org/whisper.cpp/archive/refs/tags/v$V.tar.gz"
echo "$SHA  $t/src.tgz" | shasum -a 256 -c - >/dev/null
tar -xzf "$t/src.tgz" -C "$t"
cmake -S "$t/whisper.cpp-$V" -B "$t/b" -DCMAKE_BUILD_TYPE=Release -DCMAKE_OSX_DEPLOYMENT_TARGET=13.0 \
  -DBUILD_SHARED_LIBS=OFF -DGGML_NATIVE=OFF -DGGML_METAL_EMBED_LIBRARY=ON -DGGML_OPENMP=OFF \
  -DWHISPER_BUILD_TESTS=OFF -DWHISPER_SDL2=OFF > "$t/log" 2>&1 || { tail -20 "$t/log"; exit 1; }
cmake --build "$t/b" --target whisper-server -j 8 > "$t/log" 2>&1 || { tail -20 "$t/log"; exit 1; }
mkdir -p "$out"
strip -x -o "$out/whisper-server" "$t/b/bin/whisper-server"
cp "$t/whisper.cpp-$V/LICENSE" "$out/whisper-LICENSE.txt"
echo "$V-$(uname -m)" > "$out/version"
