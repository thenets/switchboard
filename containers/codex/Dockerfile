FROM node:22-bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends git ca-certificates curl ripgrep python3 \
 && rm -rf /var/lib/apt/lists/*

ARG CODEX_VERSION=0.177.4
RUN npm install -g @openai/codex@${CODEX_VERSION} && npm cache clean --force

COPY switchboard /usr/local/bin/switchboard
COPY sb-relay /usr/local/bin/sb-relay
LABEL org.thenets.switchboard.relay="1"

USER node
ENV TERM=xterm-256color HOME=/home/node CODEX_HOME=/home/node/.codex
WORKDIR /work
CMD ["codex"]
