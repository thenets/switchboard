## What this is

The server of Switchboard, a personal tool: it runs coding agents in
terminal sessions on one machine and serves a companion iPhone app. These
downloads are what the server's own updater fetches; they are not meant to
be installed by hand.

## What is in a release

One tarball per system and CPU. Each holds `bin/switchboard`, the
`sb-node` helper for every machine the server can reach, and
`compat.json`, the compatibility numbers the updater checks before it
switches to the new build. Every file is signed with the site's key, and
the channel's `manifest.json` is signed too.
