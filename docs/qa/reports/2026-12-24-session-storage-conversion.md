# Session storage conversion lab

Scenario: `RT-session-storage-conversion`. Result: pass, with the limits at the end.

## Setup

- One isolated lab on macOS (Apple silicon, 16 cores, internal SSD), made with `eng-qa-bootstrap` and removed
  after the walk. All data is synthetic. No real provider and no account was used.
- Other work on the computer made most of the load. Each time below has the load average beside it.
- Old release: v0.7.4, the last release that does not require an account to create a session.
- New build: 0b790301b for steps 2, 3 and 7, and d07918fe5 for steps 4, 5 and 6. The second head changes only the
  retry of a stored event.
- Data: one session with 8,170 events (40 prompts, `events.db` 506 MB) and five with 210 events (13 MB each). Each
  prompt has 100 commands with about 60 KB of output.

| Migration | v0.7.4 | v0.8.16 | New build |
| --- | --- | --- | --- |
| Session database | 11 | 16 | 17 |
| Global database | 205 | 265 | 267 |

Steps 2, 3 and 7 upgrade directly from v0.7.4. Steps 4, 5 and 6 use a copy that v0.8.16 started one time, so its
migrations ran first.

## Results

| Step | Result | Load |
| --- | --- | --- |
| 2. Conversion | Six sessions, 572 MB to 37 MB, 81 MB written, 16 s. Large session: 509 MB to 32 MB. | 26 to 34 |
| 3. Content | All 9,220 events and all histories have identical bytes before and after the conversion. | |
| 4. Prompt while rows are converted | 0.33 s. The same pass then converted the session. | 32 |
| 4. Prompt during the compaction | 0.65 s. The compaction stopped and left no file. A pass after a restart converted the session, 509 MB to 32 MB. | 37 |
| 4. Same prompt before the conversion | 0.41 s | 36 |
| 5. Delete with 1,984 of 8,000 rows converted | 0.21 s. The directory and the catalog rows were absent. The other five sessions were converted. | 16 |
| 6. Daemon stop with 1,728 of 8,000 rows converted | 0.25 s. After a start the conversion continued, and all content has the same bytes as in step 3. | 34 |
| 7. Restart after the conversion | No new conversion and no changed file. | 20 to 38 |

The times of step 4 include the start of the synthetic agent and one short turn. `quick_check` was `ok` for
the six databases after step 2, and for the large one after step 4. After the prompts of step 4, the old events are equal and only the new turns were added.

**The size result is not a prediction.** The synthetic text compresses much better than real sessions, which hold many
base64 images.

**Difference from v0.7.4.** The new build returns seven more fields for each tool event: `tool_identity_strength`,
`tool_visibility`, `tool_category`, `tool_target`, `canonical_tool_id`, `tool_kind` and `tool_outcome`. They come from
#2388. No other value changed. The difference is the same before the conversion.

**Verification at boot.** The first boot after the upgrade changes each database, and a file that changed less than two
seconds before gets no proof. So the second boot verifies each database one time: 37 ms for the six converted databases.
A control without a conversion did the same (58 ms). When a proof existed before the conversion, the next boot kept
it: five sessions were not opened, and only the session with a new prompt was.

**First boot of the new build.** The upgrade of the six session databases took 7.4 s from v0.7.4 and 0.5 s from the copy
that v0.8.16 migrated.

## Limits

- No session was written by v0.8.16 itself, because that release requires an account.
- The prompt during the compaction was sent at one point of one compaction, on one disk. The CI benchmark measures eight
  points.
- The later pass came from a restart. The walk did not wait for the interval of 15 minutes.
