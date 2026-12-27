#!/bin/sh
# Builds the controller image and loads it into a kind cluster (default: ask-shalom-poc).
# The same image is the stand-in sidecar until the real one lands.
set -eu
cluster=${1:-ask-shalom-poc}
here=$(cd "$(dirname "$0")" && pwd)
arch=$(docker info --format '{{.Architecture}}' | sed 's/aarch64/arm64/; s/x86_64/amd64/')

(cd "$here/../.." && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags=-s -o "$here/bin/controller-k8s" ./cmd/controller-k8s)
docker build -q -t ask-shalom/controller-k8s:dev "$here"
kind load docker-image ask-shalom/controller-k8s:dev --name "$cluster"
# The placeholder agent image, for program kinds with no registered program yet.
docker image inspect alpine:latest >/dev/null 2>&1 || docker pull -q alpine:latest
kind load docker-image alpine:latest --name "$cluster"
