# One Claude Code agent session. Built by `make agent-images`; run by the
# switchboard server with only the project folder mounted, on the workers'
# network, like opencode (internal/agent/agents/claude.toml,
# docs/harnesses.md).
FROM node:22-bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends git ca-certificates curl ripgrep python3 \
 && rm -rf /var/lib/apt/lists/*

# Pinned: the claude adapter was tested on 2.1.x (internal/native/claude.go).
ARG CLAUDE_VERSION=2.1.346
RUN npm install -g @anthropic-ai/claude-code@${CLAUDE_VERSION} && npm cache clean --force

COPY switchboard /usr/local/bin/switchboard
# The structured-mode relay (cmd/sb-relay, built by `make agent-images`):
# runs `claude -p` in stream-json mode and relays it through /switchboard.
COPY sb-relay /usr/local/bin/sb-relay
LABEL org.thenets.switchboard.relay="1"

# The sign-in (docs/harnesses.md §4, option D): when this server has an
# Anthropic API key file for Claude Code ([container] api_key_file in
# claude.toml), the server mounts it read-only at /run/anthropic/api-key and
# Claude Code reads it through apiKeyHelper: never in argv, env or logs.
# Managed settings, so both the terminal and `claude -p --setting-sources
# project` (sb-relay) load it. Without the file the helper fails and Claude
# Code says it isn't signed in; the server refuses such starts first.
RUN mkdir -p /etc/claude-code \
 && printf '{\n  "apiKeyHelper": "cat /run/anthropic/api-key"\n}\n' > /etc/claude-code/managed-settings.json
LABEL org.thenets.switchboard.api-key="/run/anthropic/api-key"

# Not root. The image holds no credentials; the only one it gets is the
# read-only key file above. Its config lives in the container and goes
# with it (--rm).
USER node
ENV TERM=xterm-256color HOME=/home/node \
    DISABLE_AUTOUPDATER=1 CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
RUN mkdir -p /home/node/.claude && printf '{"hasCompletedOnboarding":true}\n' > /home/node/.claude.json
WORKDIR /work
CMD ["claude"]
