# Daemon performance with concurrent sessions

Use this guide with the [ACP harness](acp-harness.md) to measure a complete session.
Keep the provider, model, tool set, workspace scope, credentials and workload constant.
Measure agent startup, tool discovery, the first text, steady output and idle memory separately.

## Implementation and verification map

| Slice | Contract | Verification |
| --- | --- | --- |
| S1 | Use the updated SQLite allocator. Release idle page caches after two minutes. Keep connections open. | Isolated Darwin footprint test and doctor parity |
| S2 | Share immutable tool and SDK objects. Refresh both transports before each list. Keep permissions and secret checks specific to each caller. | Catalog heap, concurrent refresh and two-profile tests |
| S3 | Allow direct HTTP with other MCP servers. Separate call identities. Use stdio after a failed HTTP start. | Transport parity, revocation, adapter canary and heap tests |
| S4 | Read up to 100 rows per request. Limit progress reads to one per visible session per second. Reconcile the list every 30 seconds. | Route contracts, fake clock and browser list and board tests |
| S5 | Share frozen permission policies. Select a scan interval from live activity. Poll process views only while visible. | Mutation isolation, fake clock and Darwin process table tests |
| S6 | Track committed changes in SQLite. Load a consistent row snapshot for facets and attention. | Commit, rollback, savepoint, concurrent refresh and SQL parity tests |
| S7 | Serve supported page, pin, hierarchy and board queries from the same snapshot. | SQL and memory parity, full cursor walks and paired benchmarks |
| S8 | Store card facts in the part header. Select references before the blob reader collects hashes. Retain the default inline shape. | Page, delta, patch, legacy entry and detail route tests |
| S9 | Read omitted tool content on demand. Share requests from open, copy and find. Show a retry action on failure. | Component, localization and browser tests |
| S10 | Share decoded, completed entries across readers. Limit the daemon cache to 64 MiB. | Concurrent streams, cancellation, mutation and invalidation tests |
| S11 | Commit the first visible text after a pause without a timer. Keep one fixed deadline per subsequent batch. | Virtual clock, split secret, failure and cancellation tests |
| S12 | Apply a search page in a set of SQL statements. Retain FTS5 triggers and transaction boundaries. | Compare the index with individual writes. Check counts, contents and rollback. |
| S13 | Combine repeated diagnostics. Check the telemetry size limit per batch and preserve per-row admission at the boundary. | Warning recovery, suppressed names, link scope and telemetry boundary tests |
| S14 | Use a saved MCP listing only for a matching identity. Verify the live tool before dispatch. Select current credentials for each request. | Restart, credential changes, secret registration and concurrent readers |
| S15 | Shorten large external schemas for lists. Use the full schema for validation. | Size, required fields, omitted fields and tool information tests |
| S16 | Measure MCP over ACP in an isolated adapter process. Record negotiation separately from discovery. | ACP adapter handshakes in the runtime workflow |
| S17 | Exercise the combined journeys. Record benchmark medians and the 24-hour footprint separately. | Integration and browser suites, runtime workflow and reference computer |

## Read contracts

Check the capabilities of the selected computer. Older daemons can serve full lists and inline transcripts.

- For `session_rows.v1`, use `GET /api/sessions/rows?workspace_id=WORKSPACE&session_id=A&session_id=B`.
  Apply the same workspace and profile rules as the list. The `missing` set includes inaccessible and absent sessions.
  Keep the label fields from the current list. Their values depend on the list query.
- For `tool_details.v1`, use `tool_details=reference` on transcript pages and transcript frames.
  Raw frames and inherited history require inline details. Small, running, message and subagent parts remain complete.
  Omitted images retain references. Use the requested image mode on the detail read.
- Read a part with `GET /api/sessions/SESSION/transcript/tools/CALL?entry_id=ENTRY`.
  Encode each identifier. The route checks session access and returns `Cache-Control: no-store`.
  Both read routes also have workspace paths. Use the same paths over HTTP and UDS.

A cache hit cannot grant access. The row reader uses committed revisions and falls back to SQL on an unstable snapshot.
A rollback can cause an extra read. It must never expose an uncommitted row.
A shared fact or more than 500 changed IDs triggers a complete load.
Above 50,000 saved sessions the reader releases the snapshot and uses SQL. It checks the size again after a change.
Time-sensitive filters use the time of the read.

The history cache separates sessions, epochs, generations, entry revisions and detail modes.
A page query still selects the entries. A rewind, clear or deletion invalidates prior history.
A closed card can retain short input fields up to 512 bytes each.
Use `details.updated_sequence` to identify a tool revision. Match it with `part_updated_sequence` in the detail response.
An update to another part can change the entry sequence while the tool revision stays the same.
The app discards a late detail response when the selection or tool revision changes.

## Latency and resource limits

After at least 25 ms without text, the first visible text can join chunks already in the queue.
The pump never waits for another chunk at that boundary.
The secret filter can hold a prefix. That prefix starts no deadline and produces no empty event.
Each later batch ends within 25 ms of its first event, or at 64 events or 256 KiB.
The commit precedes delivery. A failed write cannot display text that a restart would lose.

A stream at rest can send a committed frame immediately.
Subsequent frames rest for four times the previous write duration, subject to frame size and a 25 to 250 ms range.
A 50 ms write therefore needs at least 200 ms of rest.
Permissions, questions and terminal events bypass that rest.

Check known process trees every 250 ms during tool activity.
Scan all processes every five seconds during a turn and every 30 seconds while sessions wait.
The open process view refreshes every five seconds.
Telemetry retains the configured limit and expiration policy. No early deletion occurs to admit newer activity.

Refresh a saved MCP listing after 24 hours. A changed definition, credential or secret can invalidate it earlier.
The first call must pass a live check. A cached listing cannot replace a permission decision.
The default value of `tools.hosted_mcp.schema_max_bytes` is 5,000.
Set it to zero to keep full schemas, or use 1,000 to 1,000,000 bytes.
Inspect the full descriptor and `listed_schema` with `compozy__tool_info`.
Remove the new configuration key before a downgrade to a daemon that rejects unknown keys.

## Measurements

Read the evidence with `compozy doctor -o json | jq '.items[] | select(.id == "runtime.memory") | .evidence'`.
Compare `resident_memory_bytes`, `non_go_memory_bytes` and `sqlite_cache_bytes` at the same instant.
Record tool catalog, session row and history cache bytes alongside the HTTP and stdio session counts.
These counters describe overlapping memory. Do not add them to the process footprint.

| Workload | Target or observation |
| --- | --- |
| Open SQLite databases after two idle minutes on macOS | Footprint below half the peak |
| Shared catalogs for 100 sessions and 800 tools | At most 10% of the separate catalog heap |
| Default list with 5,000 saved and 25 live sessions | Median at most 20 ms on the reference computer |
| 10,000 row updates | Compare write times with and without tracking. Investigate an increase above 5%. |
| First text after a pause | No more than 5 ms of added delay beyond the commit with a stream at rest |
| Search page of 200 entries | One FTS5 flush per table |
| Direct hosted HTTP | No hosted helper process for an eligible session |
| Reference Mac with at least 25 live sessions after 24 hours | Daemon footprint below 1.8 GB |

These are acceptance targets. Only a result from the stated workload can establish each value.
The runtime workflow reports five samples per reader and per write path.
Compare their medians on one runner. Keep these results separate from the six-sample base and head comparison.
For each adapter, record its exact version, capability flags, session result and discovery count.
An accountless refusal gives no evidence about behavior after login.
[Codex uses an internal HTTP bridge](https://github.com/agentclientprotocol/codex-acp/blob/main/docs/mcp-over-acp.md) for MCP over ACP.
Do not infer a lower latency from a smaller number of daemon listeners.

For release evidence, run the [memory scenario](../qa/scenarios/MS-daemon-memory-reporting.md) in an isolated home.
Keep the same daemon and at least 25 live sessions throughout the observation.
Record the peak during work, the value after two idle minutes and the value at 24 hours.
Reject a run after a restart or loss of the required population.
Record missing measurements explicitly. Investigate a missed target with the memory report.
