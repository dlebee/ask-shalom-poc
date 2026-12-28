#!/bin/sh
# Grok Build's unified CLI at its latest stable release, from its official installer (which checks the
# download's SHA-256). It goes in /opt/grok, outside $HOME, because the agent's home is its disk and is
# mounted over. Self-update is off: a new version is a new image or a new VM. So is the sidebar, which
# lists the owner's other conversations.
set -eu
h=$(mktemp -d)
curl -fsSL https://x.ai/cli/unified/install.sh -o "$h/install.sh"
HOME="$h" bash "$h/install.sh"
install -D -m 0755 "$(readlink -f "$h/.grok/bin/agent-host")" /opt/grok/grok
ln -sf /opt/grok/grok /usr/local/bin/grok
mkdir -p /etc/grok
printf '[cli]\nauto_update = false\n\n[ui]\nsidebar_default_open = false\n' > /etc/grok/managed_config.toml
HOME="$h" grok --version
rm -rf "$h"
