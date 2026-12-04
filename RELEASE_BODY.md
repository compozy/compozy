## 0.8.3 - 2026-12-04

### Bug Fixes

- Stop retrying ended MCP OAuth grants and show why sign-in ended

### Features

- Offer a free-text answer on clarification choices
- Add aggregated loop run usage to the host API
- Pin subagent runtime selection with an explicit policy
- Admit native clients to the terminal stream
- Await host-mediated subagents in run-agent nodes
- Show where pinned sessions live and add a Pinned shelf
- Add a CompozyOS time zone setting and give agents a local clock

### Performance Improvements

- Reduce workspace, MCP, and Sessions board overhead (#2143)
- Accelerate sqlite, mcp dispatch, transcript redaction, and sessions board (#2149)

### Testing

- Align the workspace stub and worktree E2E with #2143 and #2149 (#2152)
