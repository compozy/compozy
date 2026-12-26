# Local observability stack

A Grafana OSS stack that receives the CompozyOS daemon's OpenTelemetry export, with dashboards and
data sources already provisioned. Use it to look at traces and metrics while you work on CompozyOS, or as a
starting point for your own collector setup. Export itself is documented on the
[telemetry export](../../packages/site/content/docs/operations/telemetry-export.mdx) page.

```
CompozyOS daemon ──OTLP──► OTel Collector ─► Tempo (traces) ──metrics-generator──┐
~/.compozy/logs ─filelog─┘        │      └─► Loki (logs)                        ▼
                                  └────────► Prometheus (metrics, exemplars) ◄───┘
                                                   ▲
                                Grafana (Tempo ↔ Loki ↔ Prometheus cross-linked)
```

| Component              | What it adds                                                                   | Port (127.0.0.1) |
| ---------------------- | ------------------------------------------------------------------------------ | ---------------- |
| OTel Collector contrib | receives OTLP; tails the daemon log file; converts delta metrics to cumulative | 4317, 4318       |
| Tempo                  | traces; metrics-generator for span RED metrics, service graph, TraceQL metrics | 3200             |
| Loki                   | daemon logs, Logs Drilldown                                                    | 3100             |
| Prometheus             | metrics through its OTLP receiver, exemplars that open the trace               | 9090             |
| Pyroscope              | stores opt-in CPU profiles from the daemon                                     | 4040             |
| Grafana                | provisioned data sources and the CompozyOS daemon dashboard                    | 3000             |

## Run

Requires Docker with Compose.

```bash
cd infra/observability
docker compose up -d
```

Turn on export in the daemon. The keys are operator-only and take effect after a restart:

```bash
compozy config set observability.otel.enabled true
compozy config set observability.otel.endpoint http://localhost:4318
compozy config set observability.otel.metric_interval 15s   # default 60s
compozy daemon restart
compozy status   # OTel: ok
```

Open <http://localhost:3000/d/compozy-daemon>.

## Where to look

- **CompozyOS daemon dashboard:** turns (p50/p95, time to first token), tokens and cost, tool calls, ACP RPC
  latency, SQLite writes, per-span latency from Tempo, recent turns (click one to open its trace), and daemon logs.
- **Explore → Tempo → TraceQL:** `{resource.service.name="compozy-daemon" && name="session.turn"}` lists turns.
  A turn reads `POST …/prompt → session.turn → acp session/prompt`, with `mcp.hosted.call → tool.execute`,
  `hook.dispatch` and `db.write` inside it.
- **Explore → Tempo → Service Graph** and **Drilldown → Traces / Metrics / Logs** for query-less exploration.
- From a span: **Logs for this span** (Loki, filtered by session) and **Span p95 / errors** (Prometheus).
- On a histogram panel, the exemplar dots open the trace.

## Investigate slow operations

The **CompozyOS — daemon** dashboard groups SQL read latency and pool waits by database.
**SQLite page cache** shows the last sampled cache size of open connections. Other SQLite allocations are outside this measure.
Compare GC pauses with scheduling delays and allocation rates. Check the Web route, interaction source and desktop process type.
The checkpoint panel separates each stage and outcome. Automatic capture counts show the last hour.

## Continuous CPU profiles

The Compose stack binds Pyroscope to `127.0.0.1:4040`. The daemon sends no profiles by default.
Enable export in the global configuration. The parent `observability.enabled` switch must be on. OTLP is independent.

```bash
compozy config set observability.pyroscope.enabled true
compozy daemon restart
```

In Grafana, open **Explore → Pyroscope**. Select the CPU profile for `compozy-daemon`.
Each complete window covers 15 seconds. Manual and automatic captures interrupt a window. The daemon discards interrupted windows.
The client sends [pprof data directly to Pyroscope](https://grafana.com/docs/pyroscope/latest/reference-server-api/#ingestion).
It uses no HTTP proxy or redirects. Pyroscope stores data in the `pyroscope-data` volume.

Set `observability.pyroscope.enabled` to `false` and restart the daemon to stop export.
For another local port, change the Compose host port and `observability.pyroscope.port` together.
Keep the internal port at 4040 for Grafana.

## Settings

| Variable                 | Default           | Use                                                                      |
| ------------------------ | ----------------- | ------------------------------------------------------------------------ |
| `COMPOZY_LOG_DIR`        | `~/.compozy/logs` | Daemon log directory the collector tails.                                |
| `COMPOZY_LOG_TZ`         | `UTC`             | Time zone of the daemon's plain-text log lines, such as `Europe/Berlin`. |
| `LOCAL_UID`, `LOCAL_GID` | `1000`            | User the collector runs as; it must be able to read the log directory.   |

## Notes

- The daemon sends traces and metrics over OTLP. Pyroscope receives CPU profiles separately. Logs come from the collector tailing `compozy.log` from its end, so
  older lines are not imported. Log lines carry `session_id`, not `trace_id`, so trace-to-logs links by session.
- Retention: Prometheus 30 days, Tempo and Loki 14 days. Data lives in the `compozy-observability_*` Docker volumes;
  `docker compose down -v` removes it.
- There is no authentication. Every port binds to 127.0.0.1; do not expose this stack on a network.
- Any other OTLP client can send to the same collector on `localhost:4317` (gRPC) or `localhost:4318` (HTTP).

## Compare performance across commits

Open **Actions → Runtime benchmarks**. Each pull request selects the Go packages and Web transformations that its changes affect.
The daemon comparison runs for its benchmark files and the measured entry points in `DAEMON_FILES` in `scripts/check-runtime-benchmarks.py`.
Update that list when a measured function moves. Workflow and checker changes run the full set.
The summary compares medians on the same runner. Timing differences are informational. The separate search check requires p95 below 100 ms.
Missing samples, different workloads and Web checksum errors still fail the job.

The daily run measures all workloads on `main` at 04:23 UTC. Download artifacts from several runs to compare weeks.
Only the daily comparison saves the weekly Go benchmark cache. Pull requests restore it.
Both revisions use `-trimpath` so that unchanged packages can use the same cache across checkout directories.
The summary shows the uncompressed cache size. Check **Actions → Caches** for the compressed size under `runtime-benchmarks`.
Each runtime artifact contains the commit pair, raw samples and `medians.md`. The search artifact name includes the head commit.
Daily artifacts expire after 90 days. Pull request artifacts expire after 14 days.

For separate diagnostics, run these commands from `web/` with the repository dependencies and generated messages available.

```bash
bun run benchmark:home-live
bun run benchmark:runtime-selector
bun run benchmark:session-cache
bun run benchmark:concurrent-sessions .. /absolute/path/to/compozy /absolute/output/directory 32
```

The first three measure synthetic CPU workloads. The last requires Playwright Chromium and a matching daemon binary.
It accepts 16 to 64 active sessions. Use the same count on both commits.
