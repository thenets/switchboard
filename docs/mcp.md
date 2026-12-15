# Web MCP servers

In Switchboard on iPhone, open **Access → MCP servers** and add the server's
HTTPS endpoint. Choose **Bearer token** to paste a token, or **Sign in with
OAuth** to authorize in the system browser. Test the connection to see the
provider's tools. Under **Available to**, turn on **Main chat and voice** or select individual worker
channels. You can replace the token, reconnect OAuth, disable the connection,
or remove it from the same screen.

Choose an **Approval policy** in the server details. It applies to Main
and the channels that have access to this connection.

- **Ask every time** is the default. Pending approvals appear in Main and
  the originating channel. Allow or deny applies to that call only.
- To allow specific read-only tools, start with **Ask every time**, test the
  connection and turn on **Run without asking** for each trusted tool.
  If the tool definition changes, review it again.
- **Allow read-only** trusts the provider's read-only labels, including
  new tools. Other calls require approval.
- **Allow read and write** allows all current and future tools on this
  connection to run automatically, including tools that change data.

Use **Require approval for all tools** to reset the policy. Saved policies
persist across restarts for the same credential grant. Replacing credentials,
changing the endpoint or private trust settings, or adding access to Main
or another channel clears automatic approvals. Switchboard keeps credentials
in its private state directory.

The channel assistant can use connections enabled for its channel even
when the worker is stopped or busy. It follows the same tool approval
rules. Pending calls and results belong to the originating channel and
Task conversation. Ask for the result there after approving the request.
Changing workers does not transfer access to their own tool calls.

## Deployment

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

## Streamable HTTP compatibility

| Protocol revision | Handshake | Verified coverage |
| --- | --- | --- |
| 2026-07-28 | `server/discover` | Bearer and OAuth fixtures. Bearer fixture covers JSON and request-scoped event streams. |
| 2025-11-25 | `initialize` | OAuth fixture covers JSON discovery and calls, session IDs, and session cleanup. |
| 2025-06-18 | `initialize` | Disposable DedForge checkout returned `list_routines` using a read-scoped API token. |
| 2025-03-26 | `initialize` | Accepted by the broker. Verification against a provider is pending. |

## Verify

Connect a bearer-token server and an OAuth server. Discover a harmless read-only
tool and call it from main Chat and from an opted-in channel. Verify that an
unselected channel cannot discover it. Enable **Run without asking** for that
tool and verify that other tools, including writes, still wait for approval.
Deny a write and verify the provider never receives the call. Disable the
connection and verify that new calls are blocked. To test OAuth renewal, let
the fixture token expire and confirm the next request refreshes it or asks you
to reconnect.

[MCP authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)
and [MCP transports](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports).
