# QA Run Report — 2026-12-10 — profile-runtime #2231 operator TCP continuation

- **SHA:** `3760cb6748f0685d624aa16d0accabe24ebd4c8e`.
- **Charter:** CH-profile-runtime-2231; Ada, local CLI, Feature Tour.
- **Verdict:** Blocked (partial evidence; not a full SPEC or delivery pass).
- **Prior reports:** `2026-12-10-profile-runtime-2231.md` and `2026-12-10-profile-runtime-2231-operator.md` are preserved.

## Lab and commands

The official targeted bootstrap succeeded without providers: `TMPDIR=/tmp python3 .agents/skills/eng/eng-qa-bootstrap/scripts/bootstrap-qa-env.py --scenario profile-runtime-2231-operator --repo-root . --workspace-root /home/carlos/.cache/cp2231.sfP332 --profile targeted --required-surface cli --required-surface runtime`. Manifest and full command/output transcript: `/home/carlos/.cache/cp2231.sfP332/compozy-profile-runtime-2231-operator-20261210-135540-267868-lab/qa-artifacts/qa/bootstrap-manifest.json` and `operator-steps.txt` in the same directory. Runtime was `/tmp/compozyqa-919772a6a242/runtime`, port `57725`; no provider credentials or shared daemon were used.

Binary: `GOTOOLCHAIN=local GOPROXY=off GOTMPDIR=/home/carlos/.cache/cp2231.sfP332/buildtmp go build -ldflags='-s -w' -o /home/carlos/.cache/cp2231.sfP332/compozy ./cmd/compozy`. Operator entered via `compozy profile current -o json`; it returned `default` from source `default`, without the prior session identity refusal. Commands in the transcript include profile create/use, config set/get/reload, agent info/list and workspace add. Profile file writes reported restart-required; reload established the fixture before the switch checks.

## Observations

- After setup, `config get agents.overrides.general --scope profile --profile pv1 -o json` returned `PROFILE-ONE` and provider `codex`; after selecting pv1, global `agent info general` and `agent list` returned the same model/provider. Selecting pv2 changed both reads to `PROFILE-TWO` without daemon restart. Switching back to pv1 returned `PROFILE-ONE` on the next read.
- With a configured global model, selecting `default` returned `GLOBAL-MODEL`. Initial no-selection `profile current` resolved `default`; that initial empty global configuration produced no `effective_runtime`, so the no-selection case with a nonempty global model was not separately proven.
- With pv1 remembered and outside a workspace, `agent info general --profile pv2` reported `PROFILE-ONE`: explicit resource selection did not replace the remembered runtime layer for this shared agent. A distinct profile-only catalog was not established: `agent create ... --profile pv2` produced a global resource visible in both reads. Full resource-catalog isolation remains unverified.
- With `WORKSPACE-MODEL` written via `config set ... --scope workspace --workspace operator-lab`, explicit workspace `agent info` returned that model above the remembered profile. An attempted profile write with `--workspace` targeted the personal profile file and reported `workspace wins`; it did not establish a workspace-profile overlay. That layer's precedence remains unverified.
- Outside the workspace, reload receipts for pv1 and pv2 showed distinct active hashes (`76a730…` and `55e153…`) and generations 7 and 8. This observes generation coverage but does not isolate every cause of generation changes.
- `profile use missing-profile` returned `profile_not_found`; `profile current` and the subsequent runtime read remained on the preceding selection. This is not an injected failure of the daemon's profile lookup; recovery from that internal failure remains unverified.
- The initial profile writes were visible through `config get` while runtime omitted `effective_runtime` until `config reload`; this is consistent with their restart-required receipt and is not treated as a switch failure.

## Audit and cleanup

The strict auditor exited 2 with C14: no local gate evidence. No local test, lint, or gate was run because the repository reserves those checks to CI and the requested exception was the operator journey. Audit receipt: `qa/qa-audit-report.md` beside the manifest. No claim is made about CI, docs coverage, wire compatibility, or release readiness.

The manifest teardown reported `clean: true`, but its daemon PID record was skipped as identity changed across the sandbox PID namespace. The foreground daemon's own command session was then interrupted and exited; a direct local TCP connection to port `57725` returned 111 (refused). The preliminary TCP bootstrap lab was also torn down with `clean: true`. No owned process remains running in the command sessions. Previous reports and partial evidence remain intact.
