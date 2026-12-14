# The main session: a Claude Agent SDK program (main.mjs) that talks to Luiz
# and drives worker sessions through the switchboard API. Built by
# `make agent-images`; run by the server on the control network, which
# reaches the internet and the switchboard server's port, nothing else on
# the LAN (internal/agent/agents/main.toml). The image holds no credentials:
# the API key and the main-role token are mounted read-only at run time.
FROM node:22-bookworm-slim

ARG AGENT_SDK_VERSION=0.3.341
WORKDIR /app
COPY package.json ./
RUN npm install --omit=dev @anthropic-ai/claude-agent-sdk@${AGENT_SDK_VERSION} zod@4 \
 && npm cache clean --force

# The Linux build of the switchboard CLI: pinned TLS, the token from
# /run/switchboard/client.json.
COPY switchboard /usr/local/bin/switchboard
COPY main.mjs args.mjs working-state.mjs ./

USER node
ENV TERM=xterm-256color HOME=/home/node
WORKDIR /home/node
CMD ["node", "/app/main.mjs"]
