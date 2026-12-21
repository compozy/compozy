## 0.8.14 - 2026-12-21

### Bug Fixes

- Replace rail language menu with country flags and custom combobox (#2386)
- Normalize vertical spacing across agent session messages (#2387)
- Stop notification storm, stack toasts, and add parent escalation (#2383)
- Recover interrupted Antigravity swarm setup (#2391)
- Report session label manage denial as workspace access denied (#2381)
- Resolve @user scope for subagent routes (#2377)
- Align integrated browser flows with current prototype states
- Keep prototypes and drafts free of data hooks
- Keep API adapters out of prototype imports
- Import API error classes from their new modules
- Keep the session message receiver free of hosted native tools
- Format the API error class imports
- Stop Cobra completion callbacks from retaining CLI command trees
- Keep CompozyOS tools reachable above the Codex 2,048-tool limit (#2395)
- Reconcile terminal input and preserve idle close safety
- Preserve terminal preview sources and recover hidden output safely
- Resolve terminal lint findings, activity query typing, and exit frame seq
- Format terminal appearance setting keys
- Replace CSI strip regex with parser and fix Uint8Array assertion

### Features

- Make the session spawn max_children default configurable (#2378)
- Scope browser data to the CompozyOS profile and unpin All Projects (#2384)
- Unified cross-harness tool calls, inspectors, and quiet permission audit (#2388)
- Mark assistant answers sent to other sessions (#2392)
- Close idle terminals safely and improve navigation, recovery and agent handoff (#2394)

### Testing

- Drive the language perf census through the rail combobox
- Isolate checkpoint tests from global git excludes and macOS temp symlinks
- Stabilize desktop zoom refit and dismiss close-conflict toast in terminal e2e

### Release Notes

#### Fixes

##### Built CompozyOS with the Go 1.27.5 security release

Release binaries and the container image now build with Go 1.27.5. This picks up the upstream
security fixes in `encoding/json`, `mime/multipart`, `net/http`, `crypto/x509`, cgo, the `go`
command, the compiler and the linker from Go 1.27.4 and Go 1.27.5. Source builds require Go 1.27.5.
No operator action is required.
