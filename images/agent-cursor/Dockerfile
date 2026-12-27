# Ask Shalom agent image for the Cursor CLI (Grok Build models): tmux, cursor-agent at its latest
# release, and the session service. Build from the repo root:
#   docker build -f images/agent-cursor/Dockerfile -t ask-shalom/agent-cursor:poc .
FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/ask-shalom-session ./cmd/session-service

FROM debian:trixie-slim AS cli
RUN apt-get update && apt-get install -y --no-install-recommends \
      tmux ca-certificates curl git ripgrep less procps locales-all \
    && rm -rf /var/lib/apt/lists/*
RUN useradd --create-home --uid 1000 --shell /bin/bash agent
# The official installer (always the latest release). The version folder is moved to /opt so a
# persistent disk mounted on $HOME doesn't hide it.
USER agent
RUN curl -fsSL https://cursor.com/install | bash
USER root
RUN dir="$(dirname "$(readlink -f /home/agent/.local/bin/cursor-agent)")" \
    && cp -a "$dir" /opt/cursor-agent \
    && ln -s /opt/cursor-agent/cursor-agent /usr/local/bin/cursor-agent \
    && ln -s /opt/cursor-agent/cursor-agent /usr/local/bin/agent \
    && rm -rf /home/agent/.local/share/cursor-agent /home/agent/.local/bin/agent /home/agent/.local/bin/cursor-agent \
    && cursor-agent --version > /etc/ask-shalom-program-version

FROM cli
COPY --from=build /out/ask-shalom-session /usr/local/bin/ask-shalom-session
ENV LANG=C.UTF-8 TERM=xterm-256color \
    ASK_SHALOM_PROGRAM=cursor ASK_SHALOM_TMUX_SOCKET=/run/ask-shalom/tmux.sock
RUN mkdir -p /run/ask-shalom && chown agent:agent /run/ask-shalom
USER agent
WORKDIR /home/agent
EXPOSE 7717
ENTRYPOINT ["ask-shalom-session"]
CMD ["serve"]
