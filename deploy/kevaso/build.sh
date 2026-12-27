#!/bin/sh
# Builds the linux controller-kevaso binaries that target/kevaso's InstallDefinition uploads, and
# regenerates the Agent KindDefinition. Run from the repository root.
set -e
mkdir -p deploy/kevaso/bin
for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags='-s -w' \
    -o deploy/kevaso/bin/controller-kevaso-linux-$arch ./cmd/controller-kevaso
done
go run ./cmd/controller-kevaso definition > deploy/kevaso/kinddefinition.json
ls -l deploy/kevaso/bin
