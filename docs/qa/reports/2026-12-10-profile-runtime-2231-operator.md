# QA Run Report — 2026-12-10 — profile-runtime #2231 operator continuation

- **Scope:** isolated CLI/runtime profile selection and recovery, SHA `3760cb6748f0685d624aa16d0accabe24ebd4c8e`.
- **Persona:** Ada, local desktop CLI, Feature Tour.
- **Charter:** CH-profile-runtime-2231; scenario ET-profile-selection-precedence.

## Session matrix

| Charter | Status |
|---|---|
| CH-profile-runtime-2231 | Blocked (needs human verify) |

## Session debrief

The requested checkout was at the exact SHA. Two fresh targeted bootstrap attempts declared `cli` and `runtime`, with provider resources disabled. Both exited **1**, before emitting a manifest or starting a daemon:

1. With the dedicated root as `TMPDIR`, bootstrap rejected a 105-byte provider Unix socket path against its 103-byte limit. Its partial artifacts are in `/home/carlos/.cache/compozy-2231-operator.cGVXz6/labs/compozy-profile-runtime-2231-operator-20261210-135138-530558-lab/qa-artifacts/qa/`.
2. With `/tmp` for the bootstrap's documented short runtime path and the dedicated root for artifacts, `pick_free_port()` failed at `socket.socket(AF_INET, SOCK_STREAM)` with `PermissionError: [Errno 1] Operation not permitted`. The sandbox therefore denied creation of the local TCP socket required to allocate a lab port. Partial artifacts are in `/home/carlos/.cache/compozy-2231-operator.cGVXz6/labs/compozy-profile-runtime-2231-operator-20261210-135140-486938-lab/qa-artifacts/qa/`.

No daemon, provider, or other long-lived process was started by this attempt. A process listing filtered for the dedicated root and scenario found no matching survivor (exit 0). No manifest or teardown command was emitted, so canonical teardown and its `clean: true` receipt cannot be run or claimed. The failed bootstrap left partial scaffolding, preserved as evidence. No operator auth, home, or daemon was modified.

## Unverified criteria

The CLI-to-lab identity boundary was not reached, so acceptance of an operator CLI or a lab-created session remains unverified. No runtime, configuration agreement, selection or switch, explicit resource scope, workspace precedence, absent/default selection, generation change, or lookup-error recovery was observed. The strict auditor was not run because no manifest or journey evidence exists. The previous scenario verdict is not evidence for this new runtime behavior and has not been overwritten.

## Final status

**Blocked by sandbox permission.** No product defect was established and the requested journey did not run. A rerun requires an environment that permits creating and binding an isolated local TCP socket, with the same isolated-home and authorization boundaries. No third-party credentials are required for this targeted lab.
