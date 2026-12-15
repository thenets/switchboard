# Main working state and history search

Main's working state is part of the versioned server registry, which is included in normal `switchboard backup` and `switchboard restore` operations. Task assignments, current status and outstanding approvals come from the registry, plans and live permission store. Main refreshes its initial block on startup and on the Claude Agent SDK's compaction boundary. The block is capped at 8 KiB. Main can page through active work and look up the source IDs from the block.

The server tracks pending completion summaries by task ID and replays retained events from its saved cursor. When the journal has a gap or was omitted by a backup, it reconciles results with the registry. Pending result metadata survives log rotation and pruning. The server records a result's conversation entry and its handling checkpoint together. A result has a stable reply ID across reconnects and restores. A receipt in the retained journal restores a checkpoint lost in a local rollback. An independently restored backup that predates both records can offer the result again with the same reply ID.

When an owner turn is interrupted, Main checks for the existing operation or task. An uncertain outcome calls for owner verification before repeating the operation. Keep the active registry and its backup together when moving a server. A restored snapshot can only attest to operations and decisions it includes. A previously running Main can keep using the legacy terminal protocol after a server upgrade. The durable protocol starts when a current Main runtime connects and negotiates it.

## Search and retention

```sh
switchboard history search --exact -- ERR_451
switchboard history search --channel c123456 --task t234567 --from 2026-12-01T00:00:00Z -- timeout
switchboard history source item:s123456:x-456
```

Search matches a case-sensitive substring by default. `--exact` matches a whole keyword. Filters are `--session`, `--channel`, `--project` (canonical project path), `--task`, `--from` and `--to` (RFC3339, inclusive). Filters apply to entries with the corresponding identifiers. The response contains up to 20 hits, newest first with stable IDs as ties. Pass the response's `next` cursor as `--after CURSOR` with the same filters to continue. The CLI displays JSON.

The owner can search retained structured channel transcripts and conversation records. Main's search covers its own conversations and the worker or channel summaries it can already see. Both search and source lookup apply server authorization, retention and redaction. A verified project's raw action output remains available through the existing actor-scoped project action lookup. History search runs on the server.

Ended sessions follow `retention_days`, 14 days by default or 0 to keep everything. Expired content stops appearing in search and source lookups even before cleanup removes its files. Active work and undelivered status metadata remain available. A normal backup includes the registry and omits transcript journals and terminal logs.

## Review preferences

Open **Main memory** in the iOS Settings panel or use the owner CLI.

```sh
switchboard memory list
switchboard memory delete mem123456
switchboard memory confirm global report-style "Use detailed release notes."
```

A scope is `global` or `channel:CHANNEL_ID`. Confirmed decisions take precedence over inferred preferences with the same scope and topic. An inference quotes a turn authenticated as the owner's, and deletion records that evidence ID so replay or compaction cannot restore the inferred entry. The review surface omits the source excerpt once the source conversation expires. Permissions, including standing project rules and one-time approvals, continue to come from their owner-managed settings.
