#!/bin/sh
# Builds bin/Shalom Voice Lab.app. Needs a Mac on macOS 26 with Xcode; the two downloaded models are listed
# in ask-shalom-experiments, E026.
set -eu
cd "$(dirname "$0")/../.."
sh build/darwin/whisper.sh
a="bin/Shalom Voice Lab.app/Contents"
rm -rf "bin/Shalom Voice Lab.app"; mkdir -p "$a/MacOS" "$a/Frameworks" "$a/Resources"
go build -tags production -trimpath -o "$a/MacOS/voicelab" ./cmd/voicelab
xcrun swiftc -O -swift-version 5 -o "$a/MacOS/apple-hear" cmd/voicelab/apple.swift
cp build/darwin/voice/whisper-server "$a/MacOS/"
cp build/darwin/icons.icns build/darwin/voice/whisper-LICENSE.txt "$a/Resources/"
cp cmd/voicelab/Info.plist "$a/"
mod="$(go list -m -f '{{.Dir}}' github.com/k2-fsa/sherpa-onnx-go-macos/v2)"
case "$(uname -m)" in arm64) lib="$mod/lib/aarch64-apple-darwin" ;; *) lib="$mod/lib/x86_64-apple-darwin" ;; esac
for f in libonnxruntime.dylib libsherpa-onnx-c-api.dylib; do install -m 755 "$lib/$f" "$a/Frameworks/$f"; done
for r in $(otool -l "$a/MacOS/voicelab" | awk '/LC_RPATH/{getline; getline; print $2}'); do install_name_tool -delete_rpath "$r" "$a/MacOS/voicelab" 2>/dev/null; done
install_name_tool -add_rpath @executable_path/../Frameworks "$a/MacOS/voicelab" 2>/dev/null
xattr -cr "bin/Shalom Voice Lab.app"
codesign --force --deep --sign - "bin/Shalom Voice Lab.app" 2>/dev/null
codesign --verify --deep --strict "bin/Shalom Voice Lab.app" && echo "built bin/Shalom Voice Lab.app"
