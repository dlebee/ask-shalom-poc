# Ask Shalom agent image for Claude Code: tmux, the claude CLI at its latest release, and the session
# service (on Kevaso it runs as the silo daemon; on Kubernetes this image runs `keeper` and the
# session-service image runs next to it as the sidecar). Build from the repo root:
#   docker build -f images/agent-claude/Dockerfile -t ask-shalom/agent-claude:poc .
FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/ask-shalom-session ./cmd/session-service

FROM debian:trixie-slim AS cli
RUN apt-get update && apt-get install -y --no-install-recommends \
      tmux ca-certificates curl git ripgrep less procps \
    && rm -rf /var/lib/apt/lists/*
COPY program/toolchains.sh /tmp/toolchains.sh
RUN sh /tmp/toolchains.sh && rm /tmp/toolchains.sh
RUN useradd --create-home --uid 1000 --shell /bin/bash agent \
    && install -d -o agent -g agent /opt/claude
# The official installer, latest channel. Binaries are moved out of $HOME: the agent's home is its
# persistent disk (login, sessions) and is mounted over at run time.
ARG CLAUDE_CHANNEL=latest
# Install and move in one layer, so the image holds one copy.
USER agent
RUN curl -fsSL https://claude.ai/install.sh | bash -s -- "$CLAUDE_CHANNEL" \
    && mv "$(readlink -f /home/agent/.local/bin/claude)" /opt/claude/claude \
    && rm -rf /home/agent/.local/share/claude /home/agent/.local/bin/claude /home/agent/.cache
USER root
RUN ln -s /opt/claude/claude /usr/local/bin/claude && claude --version > /etc/ask-shalom-program-version

FROM cli
COPY --from=build /out/ask-shalom-session /usr/local/bin/ask-shalom-session
COPY --chmod=0755 program/shalom-pane.sh /usr/local/bin/shalom-pane
ENV LANG=C.UTF-8 TERM=xterm-256color DISABLE_AUTOUPDATER=1 \
    ASK_SHALOM_PROGRAM=claude ASK_SHALOM_TMUX_SOCKET=/run/ask-shalom/tmux.sock
RUN mkdir -p /run/ask-shalom && chown agent:agent /run/ask-shalom
USER agent
WORKDIR /home/agent
EXPOSE 7717
ENTRYPOINT ["ask-shalom-session"]
CMD ["serve"]
