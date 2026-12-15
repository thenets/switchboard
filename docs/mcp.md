# Web MCP servers

In Switchboard on iPhone, open **Access → MCP servers** and add the server's
HTTPS endpoint. Choose **Bearer token** to paste a token, or **Sign in with
OAuth** to authorize in the system browser. Test the connection to see the
provider's tools. Under **Available to**, turn on **Main chat and voice** or select individual worker
channels. You can replace the token, reconnect OAuth, disable the connection,
or remove it from the same screen.

Choose an approval policy for each connection. **Ask always** puts every call
in **Pending approvals** in Main. **Always allow read-only** runs tools the
provider marks read-only and asks about other calls. **Always allow read and
write** runs every tool automatically. Only use automatic policies for
providers you trust. Changing the endpoint or reconnecting with new credentials
resets the policy to **Ask always**. The server makes the remote requests and
keeps provider credentials in its private state directory.

## Deployment

- Streamable HTTP supports JSON and request-scoped event streams. The broker
  supports the 2026-07-28 protocol and earlier Streamable HTTP handshakes.
  The disposable DedForge checkout negotiated 2025-06-18 and returned a
  result for `list_routines` using its read-scoped API token.
- The Mac makes the requests, so use a URL it can reach. For a private endpoint,
  select **Allow private host** and supply the private CA if the Mac does not
  already trust it. For a separate private OAuth issuer or token host, the
  operator can repeat `serve --mcp-private-host HOST` for each specific host.
  Certificates are still verified.
- OAuth can use preregistered client details. A confidential client needs the
  provider's trusted issuer URL in addition to its ID and secret.
- The iPhone defaults to `http://127.0.0.1:49285/mcp/oauth/callback`. The
  listener runs only on the iPhone during sign-in, and returns the browser to
  Switchboard. Register that URI if supplying a client ID for the default setup.
  For providers requiring HTTPS, set
  `serve --mcp-oauth-redirect https://switchboard.example/mcp/oauth/callback`
  and register that exact URI. The HTTPS endpoint must be reachable from the
  phone's browser with a certificate it trusts. If a proxy sits in front of
  the callback, exclude the callback's query string from access logs.
- If the provider supports Client ID Metadata Documents, host the Switchboard
  client's document on HTTPS and set
  `serve --mcp-oauth-client-metadata https://example.com/switchboard-client.json`.
  Its `client_id` is that document's exact URL. Its `redirect_uris` must contain
  the registered Switchboard callback. Preregistered credentials take
  precedence. Dynamic Client Registration is supported as a fallback.
- Local and container worker channels use the Switchboard command adapter.
  SSH workers use the same commands through `sb-node mcp` when the operator
  sets `serve --mcp-worker-url https://switchboard.example:7317` to a Switchboard
  address the remote node can reach. New remote sessions receive the current
  Switchboard TLS pin and their own limited session credential. Restart a
  remote worker started before configuration or after TLS-key rotation.
  Existing main and container sessions also need a new session to load
  their updated images.

## Verify

Connect a bearer-token server and an OAuth server. Discover a harmless read-only
tool and call it from main Chat and from an opted-in channel. Verify that an
unselected channel cannot discover it. Check that a write waits for approval,
that denying it makes no provider call, and that disabling the connector prevents
new calls. To test OAuth renewal, let the fixture token expire and confirm the
next request refreshes it or asks you to reconnect.

[MCP authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)
and [MCP transports](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports).
