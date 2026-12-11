# Switchboard

A self-hosted server that runs coding-agent sessions (Claude Code today, any
terminal agent through a key file), sends them messages and collects their
answers. Voice clients and the main session come later; for now the client is
the `switchboard` CLI.

Design and plans live in OpenLinear, project "Switchboard" (TN-468 to TN-479).
How the server talks to sessions: [docs/contract.md](docs/contract.md).

## Try it

Needs Go and tmux.

```sh
make build
bin/switchboard serve &                          # 127.0.0.1:7317, state in ~/.local/state/switchboard

bin/switchboard start claude --dir ~/projects/foo --name foo
bin/switchboard approve foo                      # if it asks to trust the folder
bin/switchboard send foo "what does this repo do?"
# … prints the agent's short spoken reply
```

While a message runs, a prompt that needs you (a permission, a trust dialog)
is printed with the screen around it; answer with `switchboard approve foo`
or `switchboard deny foo` from another terminal. `switchboard attach foo`
opens the real terminal; detach with `C-b d`.

Other commands: `switchboard help`.

## Layout

- `cmd/switchboard`: the server (`serve`) and the CLI, in one binary.
- `internal/server`: registry, screen watcher, HTTP API.
- `internal/agent`: key files (`agents/*.toml`) and screen reading.
- `internal/host`: the terminal holder (tmux).
- `internal/client`: HTTP client used by the CLI.

`make test` runs the unit tests; they need neither tmux nor an agent.
