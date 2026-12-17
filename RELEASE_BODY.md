## 0.8.10 - 2026-12-17

### Bug Fixes

- Keep streamed transcript text continuous across session.mcp_changed (#2320)
- Mock process inspection in CLI integration daemon harness (#2321)
- Avoid the child wake race in session label transport tests
- Keep one session facets read per catalog wake with labels
- Refresh label rows in every workspace on label catalog wakes

### Features

- Add session labels with filter, sort and grouping (#2330)

### Performance Improvements

- Optimize CI verification, E2E sharding, flakes, and release pipeline (#2318)
