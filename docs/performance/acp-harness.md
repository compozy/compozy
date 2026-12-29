# ACP performance and compatibility

## Scope

Measure queue delay, transport cost and completion separately. A connected adapter can have no active turn.
A running command can use more CPU than its adapter.
Use a single process tree sample per observation. Count each descendant once.

See [Daemon performance](daemon-performance.md) for row reads, tool details, cache limits and the release measurements.

## Session lifecycle

| Operation | Implementation | Limit or fallback |
| --- | --- | --- |
| Select an adapter | A wrapper can accept `--compozy-acp` followed by a built-in command. Concurrent Node version probes share one result. | Keep the wrapper and its account setup. Retain the original command if selection fails. |
| Admit a delegate | Reserve capacity before expensive work. Check the parent, runtime generation, workspace, profile, worktree and permission limits again on admission. | Allow three concurrent starts and 256 queued requests. Manual spawns keep their existing timeout. |
| Handle CPU pressure | Limit automatic work to the available logical CPUs, with a minimum of two. Apply a stricter configured agent limit first. | After the admission wait, allow one delegated start per pressure sample if a slot is free. |
| Wait for a child | A queued request has a delegation ID. It can lack a child session ID. | Return a reservation with a wake when another waiting parent would consume the last slot. Restart can interrupt an unbound reservation. |
| Start a command | Pace agent terminal and pipe commands during pressure. Allow one burst per 250 ms. Use one slot per four CPUs, at least one. | Respect cancellation and the existing admission wait budget. Human commands and shells outside the terminal service do not use this queue. |
| Prepare Git state | Limit each worktree service to two simultaneous checkouts. Limit each checkpoint store to four captures. | Keep original deadlines and report queue time. Apply macOS disk throttling to private Git import processes only. |
| Serve hosted tools | Use a separate authenticated loopback endpoint for each eligible local Codex or Claude launch. Bind through the daemon socket. | Require HTTP support. Retain stdio for custom wrappers, incompatible routes, explicit stdio, proxy environments and deferred catalogs. |
| Recover startup | Renew the hosted launch after a failed process exits. Keep the old process under supervision until exit is certain. | A token from one session cannot select another. Revoke the binding when the runtime ends. |
| Finish a child | Read the final answer and tool boundaries without loading external tool blobs. Release a settled delegate after its result becomes durable. | Require idle release, resume support, matching turn and generation, and no pending runtime work. Keep the process reference after a stop failure. |
| Read a session page | Project only requested data, reuse the selected placements and fetch label keys with the page. | Keep manual ordering, ancestor visibility, effective runtime, profile and workspace filters. |
| Retain output | Preserve the start and end of terminal output with a bounded ring. Sort terminal IDs only for a refusal. | Keep byte totals, truncation status and output order. |

Before a checkout waits, the creation record stores the canonical Git common directory.
After checkout, it stores the linked admin directory. Recovery checks the repository before cleanup, even if the destination no longer exists.
Older records can lack a directory before checkout. They retain their existing branch and commit checks.

## Protocol baseline

The SDK changes start at [Coder 3527267](https://github.com/coder/acp-go-sdk/tree/35272678141a7533a7dc58977ee419ceceb6af3b).
That revision includes the [v0.20 migration](https://github.com/coder/acp-go-sdk/blob/35272678141a7533a7dc58977ee419ceceb6af3b/MIGRATION_v0.20.md)
and the [next migration](https://github.com/coder/acp-go-sdk/blob/35272678141a7533a7dc58977ee419ceceb6af3b/MIGRATION_v0.21.md).
The generator uses [ACP schema 1.39.1](https://github.com/agentclientprotocol/agent-client-protocol/releases/tag/schema-v1.39.1).
The [fork merge](https://github.com/compozy/acp-go-sdk/commit/f7b495c6bf9fea836bd44a1cd626b83d88a51d6d) retains that upstream revision in its history.
Go computes the replacement version from the fork's tags. Its `v0.13.6-0` prefix does not identify the schema.
The wire protocol remains v1. Optional draft features still require negotiation.

| Earlier fork commits | Disposition |
| --- | --- |
| `212d630813`, `9f18375229` | Keep optional backpressure and queue statistics. Preserve the [upstream byte and request limits](https://github.com/coder/acp-go-sdk/pull/139). |
| `9bd8c679fc` | Submit a steering request before the caller releases its lock. Wait asynchronously with the standard response barrier and cancellation path. |
| `ebd00ee4ba` | Use the schema's compaction types. Keep the daemon's provider-specific projection and replay handling. |
| `c44ddfb2d7`, `de49833783`, `365be815fa` | Use [upstream request ordering](https://github.com/coder/acp-go-sdk/pull/56) and [peer wait handling](https://github.com/coder/acp-go-sdk/pull/129). Keep tests for the interactions with saturation. |
| `03865e5a87`, `6c6f0d0e98`, `59cf7d1f16` | Retain the final frame, release large read buffers and preserve read errors. Accept a borrowed frame from the daemon. |

The daemon lends one newline-delimited frame to the SDK until the next read.
The SDK decodes the message before that read. Queued notifications own their parameters.
The fallback reader starts with 64 KiB. The frame limit is 10 MiB.
The daemon can reduce an oversized tool result before delivery. It keeps at most 32 MiB of one input line.
The SDK keeps separate byte budgets for notifications, inbound requests and rejection replies.
A full notification queue can wait up to five seconds. A synchronous request from the current handler can end the wait earlier.
An async request retains notification ordering and lets the queue drain.
A sustained overflow or an exhausted notification byte budget closes the connection.

The text decoder accepts message and thought chunks. It preserves raw metadata on the notification, update and text block.
Other extensions and ambiguous or invalid forms use the generated decoder.
The ingest queue combines compatible adjacent text only. It preserves large integers, provider metadata, message boundaries and terminal events.
Use [Go JSON streaming](https://pkg.go.dev/encoding/json/jsontext) to inspect large values without copying the complete object at each level.

The client keeps raw JSON for tool input, error data and metadata. It reads patch state before it applies updates.
A null tool update member preserves the prior value. An empty list can clear a collection.
The adapter can advertise initial options and additional directories. The daemon confirms effective values after setup.
Legacy adapters retain their setup fields and prompt usage.
A [token usage update](https://agentclientprotocol.com/rfds/token-usage) reports new model calls.
Sum these once per turn. Keep whole-session counts separate. A partial breakdown cannot describe all calls.

## Process ownership

[Session setup](https://agentclientprotocol.com/protocol/v1/session-setup) associates a directory and MCP servers with a session.
A session ID alone does not isolate a shell environment.
The [Codex ACP client](https://github.com/agentclientprotocol/codex-acp/blob/main/src/CodexAcpClient.ts) can host multiple threads.
The launch environment still contains the CompozyOS session identity.
A shared process also shares transport failure, notification ordering and process-group termination.

Keep dedicated processes until each thread has independent shell identity, permissions, cancellation, restart and exit verification.
For Claude, sharing a Node process can still leave one CLI per query.
Keep provider-native children distinct from managed delegates. Do not transfer a parent's authority to another session.
Use the existing [MCP transport requirements](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) for loopback access.
The [Go SDK handler](https://github.com/modelcontextprotocol/go-sdk/blob/main/mcp/streamable.go) serves authenticated requests through the existing tool service.

## Hosted MCP transports

Local Claude and Codex adapters can use direct HTTP for the full tool list or a fixed catalog.
The adapter must advertise HTTP and use a recognized command.
A launch can also include user servers. Each server keeps its position and transport.
Each direct endpoint accepts one authenticated JSON-RPC request per POST.
The daemon refreshes the list on each `tools/list` and reloads a changed catalog at the next turn.

A positive tool list threshold requires the stdio helper for deferred tools.
A custom wrapper, remote launcher, explicit `stdio`, or nonempty proxy variable also retains the helper.
HTTP-only providers receive an authenticated bridge for each stdio server.
A direct readiness failure stops the start and records `hosted_mcp.transport_fallback` once for that command.
Further starts with the same command use the helper until the daemon restarts.
Cancellation does not change the selection.

Codex can replace a stdio proxy while the previous proxy still serves calls.
Up to 16 proxies with the same verified parent can share one launch.
Each proxy has a separate bind. The first confirmed proxy owns readiness and the served digest.
After it exits, the oldest confirmed proxy takes ownership.
Direct HTTP uses one daemon bind and requires no child process.

The doctor counts ready launches in `hosted_sessions_http` and `hosted_sessions_stdio`.
Two clients of one endpoint count as one session.
Stdio calls use the bind ID and the JSON-RPC ID. Each HTTP POST has a new call identity.
To retry a delegation after a lost HTTP response, reuse its provider call ID or supply the same `idempotency_key`.

## Measurement

The runtime benchmark workflow copies identical workloads to the base revision and alternates base, head, head and base.
Each revision has six samples. Compare median time, bytes and allocations per operation.

| Workload | What it measures |
| --- | --- |
| `BenchmarkRuntimeACPDecode` | Generated SDK and specialized text decoders with the same plain and extended frames |
| `BenchmarkRuntimeACPStreams` | 1, 10, 20 and 50 open connections with 32 ordered updates each, through the SDK and daemon ingest queue |
| `BenchmarkRuntimeACPIngestAgentMessageBurst` | 64 adjacent updates before one consumer read |
| `BenchmarkRuntimeACPToolFrame` | Header inspection and reduction of a tool result with two 5 MiB copies |
| `BenchmarkConnectionFrameReader` in the SDK | Standard stream and borrowed frame reads for small and large messages |
| Catalog, label and terminal workloads | Projection, SQLite reads and output retention under the same base and head fixtures |

The [SDK reader job](https://github.com/compozy/acp-go-sdk/actions/runs/52430641455/job/162189062499) measured six samples per reader on Linux amd64.
The borrowed case starts with a complete line in memory. The stream case reads the same line from a byte reader.
These medians exclude transport I/O, JSON decoding and handler work.

| Input | Stream | Borrowed frame | Allocations per read, stream → borrowed |
| --- | ---: | ---: | ---: |
| 256 bytes | 37.34 ns | 13.36 ns | 0 → 0 |
| 4 MiB | 2.030 ms | 0.123 ms | 7 → 0 |

Use the same machine, versions, account policy, tools, checkout and cache conditions for live comparisons.
Measure idle connections, streaming turns, command-heavy work and a second wave of delegates separately.
Record starts, peak active turns, completions, failures, cancellations, queue depth and delays at p50 and p95.
Compare physical memory, CPU, disk writes, first output and total time including admission.
Reject samples with missing events, replay gaps, lost permissions or residual processes.
Synthetic streams do not measure model latency or prove a ranking among harnesses.
