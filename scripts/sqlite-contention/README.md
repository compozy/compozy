# SQLite contention acceptance experiment

## Independent SQLite readers (#1630)

Dispatch the existing `SQLite paired load` workflow on the candidate branch
with `reader_baseline` set to the full commit SHA of the comparison baseline.
This selects the `SQLite reader contention probe` job. It builds the same
opt-in `TestSQLiteReaderContention` against both commits and runs the
pure-Go binaries sequentially on one Linux runner.

The store fixture uses 22 WAL databases: a core file, a telemetry file, and
20 small session files. CI repeats the experiment with roughly 64 MiB and
256 MiB of core table pages to measure files near the Linux read mapping
limit and files that mostly exceed it. Each receipt records the actual core
file size. Every file retains an uncheckpointed WAL tail. Two pinned
connections do primary-key reads on the core file and two workers do the
same across the telemetry and session files. The loaded arm also loops a
full table scan on a third core connection.
Both arms warm filesystem pages before measurement and use the same paced
requests and result checks. Only reads occur in the measured phase.

Compare each cohort's indexed-read p50, p95, p99, maximum and completion rate
across three unprofiled trials. Scheduled-start p99 and maximum include queueing
and scheduler delay. A separate process per arm records mutex delay at lock
release and a block profile with waiter stacks. The other-file block report
isolates the indexed readers on separate files. The page-cache and allocator
reports can overlap when an allocator call sits beneath a page-cache frame.
Compare block delays in milliseconds because the profile total also includes
the benchmark's pacing and synchronization waits.
The shared cache can also evict another connection's pages, so reader latency
includes subsequent cache misses. The `sqlite-reader-contention-<sha>` artifact
retains every trial and profile from the same-runner comparison.

For runtime context after #1625, separately dispatch `SQLite contention
acceptance` with `mutex_profile=true`. It captures 15 seconds of mutex delay
from the real daemon while 30 scripted sessions stream and the existing
HTTP readers run. That replay still checks clean restart and transcript
integrity. Its mutex profile includes writes and maintenance, so use it to
interpret the read-only experiment alongside the ordinary daemon workload.

On Linux, the shared read-only pools can map up to 64 MiB of each database
file per connection. Mapped file pages can increase reported RSS. A storage
fault accessing a mapped page or an external truncation of an open database
can terminate the daemon rather than returning a SQLite I/O error. The cap
limits mapped addresses. WAL frames and pages beyond the cap use the pager.
The read mapping is Linux-only because the paired evidence is from Linux.

## Write contention and upgrade

This harness owns issue #1227's reproducible store-level measurements. The
manual `SQLite paired load` workflow runs the heavy experiment in CI.
It builds the **same harness source** against baseline
`d35c63c9a9f70806583d8595f0279f78c5dff84f` and the dispatched head, then runs them sequentially
on one Linux runner. It never reads an operator runtime home. The experiment is
not a pull-request check: shared-runner noise failed it on unrelated changes
(#1433), so dispatch it for a change to the store, session or telemetry write path.

The fixed baseline predates the daemon upgrade gate. Build it with
`-tags sqlite_contention_baseline` to exclude that API. Only the first head
open uses `upgrade` on the copied fixture. It holds the daemon lock and
includes the verified copy and publication in the open time. The reopen
and load trials use ordinary store access. A pending upgrade fails them.

`seed` uses the production stores to create 30 sessions with 1,000 completed
turns each. `data.py` grows the baseline's retained summary ledger to at least
1 GiB using synthetic rows, all original indexes and enforced constraints. It
preserves a retired sequence high-water mark. The head's production open path
upgrades a copy. Streaming SHA-256 covers **every column of every summary**;
counts, surviving sequences, retired cursors, Observe results, integrity,
index pages/query plans and open/upgrade/reopen time are retained as JSON.

`load` runs 20 Hz transcript chunks, 5 Hz transcript reads, 4 Hz health,
2 Hz summaries and 2 Hz interactive state updates per session. A shared reader
requests the session catalog at 20 Hz. Every two seconds, 1,500 model rows and
90 process observations refresh. Model content changes once every three
refreshes, exercising both replacement and unchanged-content paths.
Each measured phase also sweeps the first six hours of retained synthetic
summaries (at least 20,000 rows), while the streams and interactive routes run.
The report records exact eligible/deleted counts. The whole sweep has a one-minute
deadline, with a stricter 30-second acceptance ceiling on every untraced head sweep; each interactive operation retains its two-second deadline. The sweep
must complete. Write holds retain the one-second budget, with the narrowly paired
COMMIT-pause decision described below.

Four 30-second pairs follow five-second warmups, alternating baseline/head
order equally (AB, BA, AB, BA). Every trial starts from a fresh copy of the same fixture. Each fixture
copy is fsynced before process launch so its bulk copy does not become work in
SQLite's first commit. The stop
boundary stops admission and waits for requests, health flush and checkpoints;
it never cancels accepted work to manufacture clean latency results. Each
request has a two-second deadline. Failed operations and long-lock/contention
messages remain in the output. They fail untraced head acceptance except for
the measured COMMIT pauses explained by their own baseline pair below.
At most four workers per process can run optional session checkpoints at once.
They wait for a slot before the 200 ms budget for connection and family lease admission starts.
Shutdown cancels the wait. Writes, idle truncation and final close do not need a slot.
The worker lifetime covers I/O so SQLite can advance the WAL backfill pointer. It has a dedicated connection and never reserves the foreground writer.
Shutdown cancels and joins it; non-deadline I/O errors remain warnings. The family lease still serializes
physical connection opens with checkpoint I/O, so a cold pool open can wait on a
slow sync until its own request deadline. A short SQLite deadline cannot interrupt
a filesystem sync already in progress; interrupting backfill does not provide
that cold-open guarantee. Final session shutdown also retains the family lease
through backfill and last-connection close, which can itself checkpoint. Caller
expiry bounds the close wait while owned cleanup finishes after an in-flight
physical open releases the lease; reopening must preserve the committed events.
Failed temporary-session starts close their recorder before acquiring the deletion
lease. If catalog deletion fails, restore the directory and reopen the recorder
without clearing history before persisting the startup diagnostic and terminal event.
A failed first close is joined with a fresh cleanup budget before reopening;
reopening depends on cleanup completion rather than a historical drain error.
Incomplete cleanup retains its resources and every close error remains explicit.
The existing start run stays tracked until that cleanup finishes, then reopens the
recorder and settles failure history. A concurrent stop detaching the session's
handle does not discard startup's captured recorder or bypass its cleanup.
Both synchronous and deferred settlement acquire the existing launch gate before
reopening or deleting storage, then honor any accepted stop through normal
canceled-start finalization. A stalled stop projection cannot expire the cleanup
owner or leave a reopened recorder behind. Cleanup survives manager cancellation,
joins recorders without optional wait methods through bounded Close attempts, and
retries an unavailable reopen before publishing stopped state or failure events.
The existing start run owns these retries and shutdown still bounds its wait.
A Stop that waited behind successful deletion revalidates the live session before
persistence, so it cannot recreate deleted metadata or catalog rows. If rollback
leaves the original directory missing, cleanup ends with ErrRecoveryPersistence
and leaves the staged directory to existing tombstone recovery instead of retrying
an impossible reopen. Retained failure persistence reserves stable event identities and retries unfinished
appends and metadata before releasing its owner. A write error reported after commit
cannot duplicate the diagnostic or terminal event. Once the batch is prepared,
a later Stop or shutdown joins its original failure outcome instead of appending
another terminal event or replacing its classification. The same owner joins the reopened
recorder through final cleanup, honoring completion even without an optional waiter.
Retained retries confirm committed event identities through the recorder's existing
query capability, including wrappers without an optional idempotent appender. The
batch completes its pending publication and post-record hooks once. A joining Stop
waits for persistence and cleanup, then receives its post-stop hook and notification.
Final settlement wakes the catalog even if attention hydration failed after commit.
Process exit is verified separately from recorder completion; a failed Stop keeps
the tracked start owner until the process can be stopped and verified.
Plain discard verifies that same process exit before staging, even when catalog
deletion would succeed.
Activation remains startup-owned until its durable commit. The existing launch
gate transfers Stop to normal finalization before post-create hooks run. Failed
activation still shares the discard gate; successful logical and ACP activation
can finalize a concurrent Stop while those hooks are pending. This preserves the terminal event, post-stop hook
and notification. Creation callbacks are serialized against terminal callbacks,
so a completed Stop cannot be followed by a delayed creation notification.
Status and paginated catalog filtering share the same pending-start projection;
cached verified stop results wait for any newer startup cleanup owner. Deferred
retained finalization takes the launch gate before removing its active projection.
Asynchronous failed activation also verifies process exit before final settlement.
Incomplete session-manager shutdown retains the daemon lock
and shared persistence until cleanup joins on retry or the old process exits,
including the foreground-start replacement path.
Shutdown retries retain daemon discovery; a terminal return from Run removes it
without releasing persistence or the singleton before owned cleanup finishes.
That extra withdrawal belongs only to the exact incomplete Shutdown attempt while
it still owns the singleton; an old Run never removes replacement discovery after
successful teardown has released the lock.
Canceled checkpoints restore their connection's busy timeout. Only canceled BEGIN
operations discard an ambiguous transaction connection.
Existing pooled reads and writes remain independent. Idle maintenance also schedules PASSIVE backfill on this worker; only its
TRUNCATE attempt stays on the writer with the existing 200 ms I/O budget. Oversized WALs
attempt TRUNCATE first (which also backfills), scheduling PASSIVE only on deferral.
A below-limit idle PASSIVE deferred by a family guard retries on the next activity
or close; no data or size guarantee depends on a new timer. Foreground deadlines and
other one-second write holds remain failures.

The modernc commit hook counts write commit attempts by core and telemetry
database. Session connectors own a separate driver, so session commit counts are
not instrumented. Operation errors and rollback hooks are reported separately;
only an error-free run supports interpreting those hooks as successful commits.
A separate pair of 15-second runs uses seccomp-filtered `strace` to sum successful `write` and
`pwrite64` return values for `.db` and `-wal`. This measures actual application
file-write volume, including clean shutdown, rather than file-size growth. It
excludes shared-memory mmap dirtying and filesystem/device amplification.
Traced runs are diagnostics only: ptrace changes scheduling and I/O enough to
exhaust deadlines in this workload. They cannot measure production throughput or
deadline compliance. Raw failures and retention counts remain in the artifact;
Diagnostic process, JSON and write-accounting failures are recorded separately
in `*-writes-error.json` and `results.json`, preserving normal acceptance.
`trace_comparable=false` marks byte rates for incomplete work as unsuitable for
efficiency comparisons. Untraced acceptance requires every operation's median
paired head/baseline rate ratio to be at least 0.95. Every head trial must contain a positive sample count for every compared
operation; missing head work cannot be hidden by a median. Runs with operation errors fail independently, so counts
cannot hide failed work. Rates and regressions are retained in the report and JSON;
latency and file-write comparisons remain visible alongside throughput.

The 5% relative budget covers the observed 0.6–2.0% median shared-runner/drain variation
without accepting a sustained 6% loss. Ratios are computed within each pair before
taking the median, retaining local runner conditions; four pairs balance run
order. Individual historical pairs varied by up to 6.3%; the median reduces
that sensitivity but can still fail if two of four pairs are slow. For fixed-count
work, 5% allows roughly 1.5 seconds of extra drain. This is an explicit noise
budget, not a statistical confidence claim. Missing or zero baseline samples
fail instead of silently reducing the paired sample count, including operations
observed only on head.
The [four-run investigation](../../docs/qa/reports/2026-11-03-sqlite-contention.md#ci-acceptance-investigation-2026-11-04)
records the evidence and limitations. That investigation measured retention
sweeps 7–10 times slower than baseline with bounded 64-row background items.
Cleanup now uses 256-row items to amortize FULL-synchronous telemetry commits.
Internal store constructors can override this default with
`telemetrydb.WithCleanupBatchSize`; nonpositive options are ignored.
The background writer still yields between bounded callbacks; it cannot preempt
an individual callback. The 30-second sweep ceiling and interactive deadlines
remain unchanged; the count-1 throughput metric cannot measure sweep duration.
The baseline remains fixed deliberately to retain the pre-change upgrade
fixture and historical contention comparison.

COMMIT-pause acceptance also uses the four same-run pairs. Transcript writes
provide the shared-storage control on both binaries. For each pair,
the budget is `max(1000 ms, baseline transcript_write max_ms)`, with no added
relative margin. The median of the four head-max/budget ratios must be at most
`1`. An individual long-hold warning can pass only when it names either the session
`append session events and transcript` transaction or the telemetry
`coalesced background writes` transaction, has a callback below one second and a
COMMIT of at least one second, and its entire elapsed time fits **its own pair's**
budget. A large baseline in another pair or a favorable median cannot excuse that
warning. Missing/nonfinite/nonpositive tail samples and baseline transcript
operation errors fail calibration. When that control is unusable, the pair uses
the unchanged absolute 1,000 ms budget instead: every such head maximum must
meet that ceiling, even if the median passes, and no COMMIT warning in that pair
is eligible for an exemption. Missing or invalid head samples still fail. An
expired historical control cannot itself prove a regression when the head meets
the absolute budget without calibration. All four head ratios remain in the
median; none is dropped. `budget_basis` records the decision for each pair.
Head operation errors, other warnings,
retention and upgrade correctness remain strict. `results.json` and `report.md`
retain every raw warning in JSON and every head warning with its individual
decision in Markdown, alongside paired maxima, budgets and ratios.

This is a conservative paired order-statistic decision, not a confidence interval
or a guarantee about individual production latency. The one-second floor retains
the original budget on fast runners. It accounts only for the transcript and telemetry COMMIT
signatures measured in #1324. The telemetry layout differs from the fixed baseline,
so the common transcript workload controls shared-storage variance rather than
comparing unlike telemetry transactions. Core holds, background callback holds
and checkpoint errors are not exempted. The [eight-run investigation](../../docs/qa/reports/2026-11-03-sqlite-contention.md#paired-transcript-commit-tail-investigation-2026-11-06)
records shared-runner fsync evidence and residual attribution limits.

The core database's checkpoint worker also owns WAL restart. A retained read
transaction prevents foreground commits from reusing a fully backfilled WAL.
Each maintenance tick advances that read mark with overlapping snapshots before
running PASSIVE outside writer admission. Backfill keeps advancing during busy
application writes. Restart is attempted at 1000 WAL frames, rather than every
tick, and idle maintenance never adds a frame. The restart obtains background
writer admission (at most 200 ms per attempt); after three deferrals it reserves
the next writer slot, cancelable by worker shutdown. It releases its read mark,
completes any remaining PASSIVE tail, and commits the existing `user_version`
unchanged. This writes one header page and synchronizes the new WAL header on
the maintenance connection before pinning a new read mark. Application writes
queue before `BEGIN IMMEDIATE` during restart I/O; existing reads use their
independent pool. Startup admission timeouts and a BUSY initial writer probe
defer priming to the worker. If an external writer takes the lock after that
probe, restart retains admission while retrying; cancellation of the startup
context can then abort database open. Long-lived external readers can defer
reuse as usual.

`synchronous=NORMAL`, the one-second maintenance cadence, shutdown backfill,
and every acceptance threshold remain unchanged. This moves the filesystem
pause out of application transactions; it does not guarantee a wall-clock
deadline for writes queued behind slow storage. The extra unchanged header-page
write per size-triggered restart and two read connections during snapshot
handover are the cost. A restart's remaining PASSIVE tail can also synchronize
the WAL and database while admission is held, before the new header sync;
queued writers can therefore span up to three sync barriers per restart.
No persisted version, schema,
application row, migration, or public contract changes. Session and telemetry
durability policies are unchanged. WAL salts in `TestStoreSQLiteHelpers` prove
the old foreground-restart control and maintenance-owned reuse over repeated
cycles; CI owns repeated paired-load and public daemon validation.

An interrupt or termination signal cancels the active experiment. Both binaries stop new database work and omit the incomplete report.
Each cleanup phase has a separate one-minute deadline. Normal trials still drain accepted writes before the final sample.

The runner's decision suite is `python3 -m unittest discover -s
scripts/sqlite-contention -p '*_test.py' -v`, also run by the workflow before the
experiment. It owns pairing, relative budgets, missing operations and strict
correctness rejection.

After a failed acceptance run, the runner preserves its result and replays the
head separately with `-runtime-trace <path>`. The Go execution trace records named
workload regions and scheduling, GC, lock and syscall events for diagnosis. It
is uploaded as `head-diagnostic.trace`; `go tool trace` can inspect it or produce
`-pprof=sync`, `-pprof=syscall` and `-pprof=sched` profiles. This replay never
replaces a measurement or turns the original failure into a passing job.

For pauses that do not recur in a replay, manually dispatch the same workflow
with `runtime_trace_trials=true`. Both binaries record Go traces during each
original trial, buffered in memory and written only after the workload drains.
The per-trial `.trace`, JSON and log files then describe the same execution.
`results.json` identifies these diagnostic timings with `runtime_trace_trials`;
they cannot replace the required uninstrumented acceptance runs. All failed
samples and the unchanged acceptance decisions remain in the artifact.
The workflow uses a separate `SQLite traced diagnostic (not acceptance)` check
name for this mode. Recording still changes CPU/GC behavior: the heap buffer
can grow to tens of megabytes, affect GC pacing and incur copying/page faults.
An abrupt process kill loses the buffered trace. These recordings can identify
syscall stacks during a pause; they are not an undisturbed GC/latency control.

For a dedicated Linux lab, build the harness in each checkout, then run:

```sh
python3 scripts/sqlite-contention/run.py \
  --baseline /path/to/baseline-binary --head /path/to/head-binary \
  --baseline-sha <baseline-sha> --head-sha <head-sha> \
  --output /new/isolated/results-directory
```

The report and raw receipts are CI artifacts. Copy the inspected conclusions
into `docs/qa/reports/2026-11-03-sqlite-contention.md`. These measurements are
synthetic store workload evidence; the separate isolated daemon exercise owns
public HTTP/SSE/UDS/CLI behavior. Neither is a live-model latency claim.

The `SQLite contention acceptance` pull-request workflow builds the daemon and the existing ACP fixture driver.
`qa.py` provisions one canonical `eng-qa-bootstrap` targeted lab, then runs the
opt-in `TestSQLiteContentionDaemonLoad` suite (`contentionload` build tag). Thirty
scripted ACP peers stream for at least 30 seconds while HTTP transcript/catalog
reads and session renames have two-second deadlines. Public UDS reads and CLI
status/Observe are captured before and after a clean restart. All accepted
transcript content must survive, health must remain readable, and no SQLite
exhaustion or one-second hold diagnostic is accepted. A forced process kill
fails the clean-restart assertion. Raw route samples and process logs are kept.

The canonical strict evidence auditor and exact manifest teardown command run
before a passing result; teardown must report `clean: true`. No operator home,
provider login, or live model is used. The heavy lab runs in CI, separately from
ordinary runtime tests. On a dedicated CI runner, reproduce with:

```sh
python3 scripts/sqlite-contention/qa.py \
  --binary /path/to/compozy --driver /path/to/acpmock-driver \
  --output /new/isolated/daemon-results
```

Review follow-up impact (#1241): checkpoint shutdown changes only internal Go
ownership and deadline handling. Native tool IDs, HTTP/UDS/CLI shapes, hooks,
extension contracts, config, workspace isolation and `skills/compozy/` are
unchanged; Web needs no update. The paired gate changes CI acceptance only.
Shutdown QA coverage is tracked in `RT-daemon-drain-admission`; heavy paired and
public daemon runs remain CI-owned.
