#!/bin/sh
# Toolchains every agent gets, so it can build and test what it's given: build tools, Python 3
# (Debian/Ubuntu's), Go and Node (LTS) from their official downloads, checked against pinned
# SHA-256 sums. Used by images/agent-* and, on Kevaso VMs, by the programs' Install steps.
# Versions were the latest stable on 2026-12-27 (go.dev/dl, nodejs.org/dist index); bump them here.
set -eu
GO_VERSION=1.27.5
GO_SHA_amd64=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91
GO_SHA_arm64=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb
NODE_VERSION=26.15.1
NODE_SHA_x64=382e7f8a496c242fcfa2063d23d7904cb5b0629a6cb059e26548f047511e41ae
NODE_SHA_arm64=47740c479c839dec174bfffccda8207540211c4d33031759fa168472f2fa6420

export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends build-essential pkg-config python3 python3-venv python3-pip \
  xz-utils unzip jq ca-certificates curl git
rm -rf /var/lib/apt/lists/*

case "$(uname -m)" in
  x86_64) goarch=amd64; nodearch=x64 ;;
  aarch64|arm64) goarch=arm64; nodearch=arm64 ;;
  *) echo "toolchains: unsupported arch $(uname -m)" >&2; exit 1 ;;
esac
tmp=$(mktemp -d)
eval "gosha=\$GO_SHA_$goarch; nodesha=\$NODE_SHA_$nodearch"

curl -fsSL -o "$tmp/go.tgz" "https://go.dev/dl/go$GO_VERSION.linux-$goarch.tar.gz"
echo "$gosha  $tmp/go.tgz" | sha256sum -c -
rm -rf /usr/local/go && tar -C /usr/local -xzf "$tmp/go.tgz"

curl -fsSL -o "$tmp/node.txz" "https://nodejs.org/dist/v$NODE_VERSION/node-v$NODE_VERSION-linux-$nodearch.tar.xz"
echo "$nodesha  $tmp/node.txz" | sha256sum -c -
rm -rf /usr/local/node && mkdir -p /usr/local/node && tar -C /usr/local/node --strip-components=1 -xJf "$tmp/node.txz"

for b in /usr/local/go/bin/* /usr/local/node/bin/*; do ln -sf "$b" /usr/local/bin/; done
rm -rf "$tmp"
go version && node --version && python3 --version
