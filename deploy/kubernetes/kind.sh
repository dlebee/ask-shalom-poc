#!/bin/sh
# Builds the controller image and the Ask Shalom images (images/), and loads them into a kind
# cluster (default: ask-shalom-poc). Images are local only; kind gets them by `kind load`.
set -eu
cluster=${1:-ask-shalom-poc}
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
arch=$(docker info --format '{{.Architecture}}' | sed 's/aarch64/arm64/; s/x86_64/amd64/')

(cd "$root" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags=-s -o "$here/bin/controller-k8s" ./cmd/controller-k8s)
docker build -q -t ask-shalom/controller-k8s:dev "$here"
for img in session-service agent-claude agent-cursor; do
  docker build -q -f "$root/images/$img/Dockerfile" -t "ask-shalom/$img:poc" "$root"
done
for img in ask-shalom/controller-k8s:dev ask-shalom/session-service:poc ask-shalom/agent-claude:poc ask-shalom/agent-cursor:poc; do
  kind load docker-image "$img" --name "$cluster"
done
# The placeholder agent image, for program kinds with no registered program.
docker image inspect alpine:latest >/dev/null 2>&1 || docker pull -q alpine:latest
kind load docker-image alpine:latest --name "$cluster"
