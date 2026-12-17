# QA Run Report — 2026-12-10 — profile-runtime #2231

- **Scope:** remembered profile runtime layer and lookup recovery.
- **Cadence tier:** targeted
- **Build:** 3760cb6748f0685d624aa16d0accabe24ebd4c8e · **Environment:** isolated CLI/runtime lab.
- **Status:** closed

## Personas

Ada, desktop CLI, local connection, Feature Tour.

## Flows in Scope

- `J-operate-profiles` — compare selected configuration with effective runtime.

## Session Matrix & Results

| Charter | Scenario | Persona | Tour | Status |
|---|---|---|---|---|
| CH-profile-runtime-2231 | ET-profile-selection-precedence | Ada | Feature Tour | Blocked (needs human verify) |

## Session Debriefs

The exact-head binary built successfully using `GOTMPDIR=/dev/shm/compozyqa-c7185a4c012c go build -ldflags='-s -w' -o /dev/shm/compozyqa-c7185a4c012c/compozy ./cmd/compozy`. The isolated daemon started successfully on its manifest socket and port. From the managed session, `COMPOZY_HOME=/tmp/compozyqa-c7185a4c012c/runtime COMPOZY_UDS_PATH=/tmp/compozyqa-c7185a4c012c/runtime/compozyd.sock COMPOZY_HTTP_PORT=39801 /dev/shm/compozyqa-c7185a4c012c/compozy profile current -o json` returned exit 69 and `session_not_found` for the originating managed session, which does not exist in the isolated daemon. No profile selection, switch, effective runtime, default, or recovery behavior was observed. The earlier build attempts failed with `disk quota exceeded`; the separate temporary filesystem allowed the build.

## Human Verifications Needed

An operator-side session attached to the isolated lab, or an authorized managed session belonging to that daemon, must walk the charter. Do not interpret unit tests as a completed live QA walk.

## Final Status

**Verdict:** Blocked. No product defect is established from the session-identity refusal. No live behavior claims are made.

The strict QA auditor exited 2: CLI/runtime journey evidence and final verification report were missing. The manifest teardown completed with `clean: true` and no survivors. Receipts: `/home/carlos/dev/qa-labs/compozy-profile-runtime-2231-20261210-120557-487415-lab/qa-artifacts/qa/qa-audit-report.md` and `teardown.json` in the same directory.

## 2026-12-10 continuation

Rechecked HEAD: `3760cb6748f0685d624aa16d0accabe24ebd4c8e`. The original lab had already been torn down cleanly and its `/dev/shm` binary removed; its manifest and failed audit remain as evidence. The managed terminal documentation states that commands inherit the originating session identity and environment overrides cannot replace it. Native tool discovery returned no capability to bind this session to a separate isolated daemon or create an operator terminal there. No new lab or provider prompt was started, and no runtime behavior was observed. A session authorized by the isolated daemon or a genuine operator context remains required.
