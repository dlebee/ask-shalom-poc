# The Ask Shalom sidecar for Kubernetes: the session service alone, with a tmux client. It talks to
# the tmux server that the agent container keeps (`ask-shalom-session keeper`) over a socket on a
# shared emptyDir, and serves /v1/panes itself. Build from the repo root:
#   docker build -f images/session-service/Dockerfile -t ask-shalom/session-service:poc .
FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/ask-shalom-session ./cmd/session-service

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends tmux ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home --uid 1000 --shell /bin/bash agent
COPY --from=build /out/ask-shalom-session /usr/local/bin/ask-shalom-session
ENV LANG=C.UTF-8 ASK_SHALOM_TMUX_SOCKET=/run/ask-shalom/tmux.sock ASK_SHALOM_PANES=serve
USER agent
EXPOSE 7717
ENTRYPOINT ["ask-shalom-session"]
CMD ["serve"]
