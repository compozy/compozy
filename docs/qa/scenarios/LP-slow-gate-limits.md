---
id: LP-slow-gate-limits
area: LP
title: Stop a slow gate at its limit and keep the other work
persona: Bruno
journey: J-configure-and-run-loop
expected: A gate node with a timeout stops its command or judge at the limit, records a timeout verdict with the last output, and follows on_result.timeout. Work that finished during the gate stays finished.
entry_points: compozy loop run; compozy loop status; HTTP/UDS loop-run routes; Web /loop-runs/:run_id
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: LP-011; LP-goal-command-judge
---

### Authored gate timeout

Run a Loop with a `gate` node that has `timeout: 30s` and a command criterion that prints one line and
then sleeps for 10 minutes. Confirm that the run halts as `failed` with reason `gate_timeout` after
about 30 seconds. The gate verdict is `timeout` and keeps the printed line. No process of the command
stays alive. Repeat with `on_result: { timeout: revise }` and confirm that the next revision starts.

### Long command output

Use a command criterion that prints 50 MiB and then one last line. Confirm that the verdict keeps the
last line, has the warning `command_output_truncated`, and that the daemon memory does not grow by the
complete output. Print the `contains` text first and 50 MiB after it, with `expect: stdout_contains`.
The gate must pass.

Add a `metric` to a command criterion that prints 50 MiB and then `{"score": 1}`. The gate must refuse
the score with `metric_score_invalid`, because the complete output is not one JSON object.

### Judge tokens and the token budget

Run a Loop whose gate uses an `agent-judge` criterion that reports its token use. Confirm that the
token total and the cost meter of the run increase by the judge tokens after each gate. Set a token
budget that only the judge can exceed and confirm that the run stops as `exhausted`.

### Other Loops during a slow gate

Run a Loop with a ten-minute gate command. During the gate, start a second Loop with one node. Confirm
these results:

- The proactive checks of an always-on agent run on time, and a worker lease that expires is recovered.
- The second run waits. After one minute, the daemon log names its execution, run, and workspace once.
- The second run starts within 15 seconds after the gate. Its coordinator execution has
  `recovery_count` 0.

### Work that ends during a gate

Put a two-minute gate and a Goal of one minute in parallel branches of the same generation. Confirm
that the Goal keeps its settled result after the gate ends, and that the run continues from both.
