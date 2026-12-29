# Session resource use on two Macs

## Baseline

The window covers 2026-12-27 from 19:22 to 19:52 UTC. Both Macs collected daemon CPU samples and Prometheus counters during normal use.
The machines had different workloads. Each column describes one machine before the change.

| Measurement | MacBook | Mac Studio |
| --- | ---: | ---: |
| Daemon CPU sample weight, seconds | 621.16 | 1,487.87 |
| Core database reads | 1,042,779 | 2,249,365 |
| Core pool wait, cumulative seconds | 2.54 | 166.70 |
| Session list requests | 729 | 1,751 |
| Session list mean, ms | 259.59 | 229.83 |
| Session facets requests | 364 | 521 |
| Session facets mean, ms | 117.49 | 169.65 |
| Attention summary requests | 216 | 360 |
| Attention summary mean, ms | 183.23 | 198.78 |
| Workspace session detail requests | 996 | 5,603 |
| Workspace session detail mean, ms | 29.99 | 51.29 |

The means divide each duration counter increase by its request count increase. The list p95 fell in the 500–750 ms histogram bucket on both machines.
Pool wait adds concurrent waits. The core counters include other daemon work.

| Inclusive CPU sample weight, seconds | MacBook | Mac Studio |
| --- | ---: | ---: |
| ListPage | 58.35 | 136.98 |
| labelListPage | 43.23 | 87.02 |
| projectActiveCatalogRows | 26.05 | 101.63 |
| readLinkedWork | 19.87 | 119.11 |
| SessionWorkFamily | 11.97 | 62.07 |
| Session process scan | 11.83 | 27.48 |
| querySessionEvents | 6.80 | 47.17 |
| latestReplyTerminal | 0.09 | 19.51 |
| Mobile push sessionEvents | 9.77 | 17.67 |
| contextEventsFromHistory | 0.78 | 13.96 |
| SessionInstanceID | 4.63 | 14.41 |
| SessionInputQueueSummary | 0.15 | 10.05 |

These stacks overlap. Do not add their times. Database latency includes time outside CPU samples.
The captures contain no Web renderer profile. No production speedup follows from these numbers.

## Changes and limits

| Path | Work removed | Contract to check |
| --- | --- | --- |
| Board, labels and search | Avoid descendant traversal for candidate state. | Only direct work sets the column and search fields. Displayed links still include descendants. |
| Label pages | Reuse live rows. Encode cursor tuples only for the selected page and the previous anchor. Skip unused badge totals. | Keep ancestor order, group counts and cursor continuity. |
| Input queue | Use separate indexes for active leases and pending injections in the current generation. | Keep generation, origin and goal filters. Distinguish an empty queue from a missing session. |
| Monitors and extension events | Omit the instance lookup when the reader only needs state or annotations. | Preserve status routing through wrappers and annotation ownership. |
| Notifications and workspace activity | Skip board reads on undecorated pages without search or column filters. | Keep instance signals, visibility, annotations, pins and selection order. |
| Tray | Exclude inactive rows without attention signals. Avoid board joins and Later totals. | Count approvals even for live sessions. Keep instance activity separate from attention. |
| Catalog stream | Replace the oldest replay entry in place. | Retain sequence gaps, scope checks and the last 32 eligible events. |
| Mobile push | Skip interaction reloads for tool and progress events. | Preserve operator requests, credential notices and replay after a phone reconnects. |
| Reply watches and extension turns | Read metadata for terminal selection and input identity. Stop at the reply watch boundary. | Keep full reads for input origin, terminal outcome and cancellation. |
| Context history | Reuse work time and ordered compaction markers. Only the latest terminal window can receive later usage. | Preserve corrections, first terminal boundaries and failed batch rollback. Each recorder owns its history. |
| Usage and state | Read one previous cost report first. Take one capability snapshot per metadata write. | Preserve currency checks, earlier reports, provider permissions and independent snapshots. |
| Event pages | Use the profile primary key after the page query selects its events. | Check the event and profile keys before and after SQLite collects statistics. |
| Indexed previews | Read five tail messages or at most five messages on each side of the anchor. | Keep full text match counts, tool anchors and transcript fallback. |
| Web | Use exact cache access, group idle layout invalidations and resolve the last transcript entry first. | Keep profile and computer scope, trailing reads, active observers and patch recovery. |
| Board | Schedule the first rename read on the next tick. Use one selection subscription per card. Skip empty bulk moves. | Keep the 25 ms interval between bursts, selection order and pending reads. |
| Processes | Share the previous index, reuse ancestry and count tree roots directly. | Preserve process identity, per-session ownership and port ordering. |
| Terminal | Borrow complete output batches and transfer owned replay frames. Trim the queue in batches. Read only the last line for eligible prompt patterns. | Preserve live buffer ownership, replay order, credit, loss accounting and multiline matches. |
| Browser | Select the session home before tab snapshots and sorting. Transfer private JPEG buffers to the viewer. | Preserve viewer restrictions, borrowed buffers and dormant tabs. |

Global migration 00279 adds a partial index for pending nonhuman injections outside goals.
SQLite reads the queue once to create the index. The migration preserves all rows.
The index includes the session, generation and mode. It excludes sent inputs that no longer need injection.
A daemon that supports only global schema 00278 refuses to open a database at 00279.
For recovery, use a daemon that supports the recorded schema version.
If rollback requires an older binary, save the complete database family with the daemon stopped before the upgrade.
Restoring that copy excludes subsequent writes. Never edit the recorded version.
The change keeps pool sizes, stream cadence and retention rules.
Checkpoint collection used 41.40 CPU seconds on the MacBook. It requires complete reference ownership before pruning.
The checkpoint file stamp shortcut still applies only to sessions without references.
Readers that need an instance binding or queue state still consult the current durable state.
No change targets Loops, Files, Automations or Marketplace.

## Comparison

Use the runtime benchmark workflow on the pull request. It compares identical workloads on the base and head.
The warm context benchmark measures projection after a recorder returns no new rows. It excludes storage, network and rendering.
The catalog publish benchmark measures one replacement in a full window without subscribers.
The attention benchmark measures the store with 2,048 rows. The full facets workload remains separate.
Each queue benchmark counts one pending agent injection among 2,048 sent inputs.
One case adds 2,047 human inputs in the current generation. The other adds 2,047 agent inputs in a previous generation.

Use the SQLite contention workflow for the 30-session daemon exercise.
For the paired run, set `workspace_baseline` to the base commit and enable `board_profile`.
Compare both daemon builds with 2,000 historical sessions. Compare both Web builds on the same daemon with 100 cards.
Report the results by workload. A ratio for one operation does not measure the entire application.
