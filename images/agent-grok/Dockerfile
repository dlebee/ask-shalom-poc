# Ask Shalom agent image for Grok Build: tmux, the unified grok CLI at its latest stable release, and
# the session service. Build from the repo root:
#   docker build -f images/agent-grok/Dockerfile -t ask-shalom/agent-grok:poc .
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
RUN useradd --create-home --uid 1000 --shell /bin/bash agent
COPY program/grok/install.sh /tmp/install.sh
RUN sh /tmp/install.sh && rm /tmp/install.sh && HOME=/tmp/v grok --version > /etc/ask-shalom-program-version && rm -rf /tmp/v

FROM cli
COPY --from=build /out/ask-shalom-session /usr/local/bin/ask-shalom-session
COPY --chmod=0755 program/shalom-pane.sh /usr/local/bin/shalom-pane
ENV LANG=C.UTF-8 TERM=xterm-256color \
    ASK_SHALOM_PROGRAM=grok ASK_SHALOM_TMUX_SOCKET=/run/ask-shalom/tmux.sock
RUN mkdir -p /run/ask-shalom && chown agent:agent /run/ask-shalom
USER agent
WORKDIR /home/agent
EXPOSE 7717
ENTRYPOINT ["ask-shalom-session"]
CMD ["serve"]
