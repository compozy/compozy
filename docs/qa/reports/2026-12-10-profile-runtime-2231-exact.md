# QA Run Report — 2026-12-10 — profile-runtime #2231 exact continuation

- **SHA:** `3760cb6748f0685d624aa16d0accabe24ebd4c8e`; snapshot tree `fa28d368bf23738497f9c6dbf3e6fba6b5dd9de6`.
- **Charter:** CH-profile-runtime-2231; Ada, local CLI and loopback HTTP, Feature Tour.
- **Verdict:** Blocked; partial evidence, not a full scenario or delivery pass.
- **Binary:** SHA-256 `88eac76a5e4211daaf5825e8de2a5b41b93222b3708d22b5cd860b6a98c4a430`. Built from the previously extracted snapshot with Go `go1.27.3`, `GOROOT=/home/carlos/.local/share/mise/installs/go/1.27.3`, isolated `GOCACHE` and `GOTMPDIR`, `GOTOOLCHAIN=local`, `GOPROXY=off`, and `-buildvcs=false` because the snapshot lacks usable Git metadata. Full build attempts and checksum: `/home/carlos/.cache/cp2231.IwJmuJ/evidence/build.txt`.

## Observations

Full command output and exit codes are in `/home/carlos/.cache/cp2231.IwJmuJ/evidence/result.txt`; the daemon listened at `127.0.0.1:35651` with the manifest's short runtime path. After setup and reload, profile config reads returned `PROFILE-ONE` and `PROFILE-TWO`. Without restarting the second daemon, switching between pv1 and pv2 made `agent info` return the corresponding model and provider; HTTP `GET /api/agents/general` independently returned the same model after each switch. `agent list` also showed pv2's model. Explicit `--profile pv2` while pv1 was remembered retained `PROFILE-ONE` for the shared general agent. This does not prove selection of a distinct profile-only resource catalog.

Selecting `default` returned `GLOBAL-MODEL` via CLI and HTTP. Initially, no selection resolved to default, but the freshly written global model was restart-required and not present in the first runtime read, so a configured global model with no remembered selection remains unverified. A workspace config override returned `WORKSPACE-MODEL` above pv1. The workspace-profile layer was not established and remains unverified. Reload receipts under pv1 and pv2 had distinct active hashes; this does not isolate every cause of a generation change. Selecting `missing-profile` returned `profile_not_found`, and the remembered pv2 and its runtime remained intact.

No live lookup fault was injected. CI run [48532531939](https://github.com/compozy/compozy/actions/runs/48532531939), on this exact SHA, passed `TestActiveConfigLoadsActiveProfileLayer/Should_propagate_lookup_errors_and_recover_without_caching_a_fallback` in Go race shard 6/8. The JSON event receipt is `/home/carlos/.cache/cp2231.IwJmuJ/evidence/ci-lookup.txt`; it covers lookup failure and recovery with and without an initialized cache, not a live fault journey.

## Isolation and cleanup

The first isolated daemon was inadvertently launched with the operator HOME. Its log reports an automatic Claude authentication status probe and `authenticated`; no login or credential write was invoked, but the probe accessed the operator environment. It was stopped immediately after discovery, and the subsequent daemon used the manifest's empty provider HOME and CODEX_HOME; its probe reported `unknown`. No shared daemon was targeted. Daemon logs are under the lab's `qa-artifacts/qa/`.

Strict audit returned exit 2 for C14, missing local gate evidence. Repository rules reserve checks to CI; no local tests, lint, or gates were run. The manifest teardown returned `clean: true`, no survivors or provider resource errors. A stale PID record was skipped because its identity changed across the sandbox namespace; both foreground command sessions exited before teardown, and TCP port 35651 returned connection refused afterward. Receipts: `/home/carlos/.cache/cp2231.IwJmuJ/evidence/audit-stdout.txt`, `teardown-stdout.txt`, and the manifest's `qa/teardown.json`.

The previous reports and historical scenario verdict are preserved. Remaining gaps are distinct profile catalog, workspace-profile precedence, no-selection global runtime, and live lookup fault recovery. No defect was established from these gaps.
