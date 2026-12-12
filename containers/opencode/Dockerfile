# One opencode agent session. Built by `make agent-images`; run by the
# switchboard server with only the project folder mounted (see
# internal/agent/agents/opencode.toml).
FROM node:22-bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends git ca-certificates curl ripgrep python3 \
 && rm -rf /var/lib/apt/lists/*

ARG OPENCODE_VERSION=2.5.1
RUN npm install -g @opencode/cli@${OPENCODE_VERSION} && npm cache clean --force

COPY switchboard /usr/local/bin/switchboard
# The structured-mode relay (cmd/sb-relay, built by `make agent-images`):
# runs `opencode serve` on loopback and relays it through /switchboard.
COPY sb-relay /usr/local/bin/sb-relay
LABEL org.thenets.switchboard.relay="1"
COPY opencode.json /home/node/.config/opencode/opencode.json
RUN chown -R node:node /home/node/.config

# Not root. The image holds no credentials: free models only.
USER node
ENV TERM=xterm-256color
WORKDIR /work
CMD ["opencode"]
