## 0.8.9 - 2026-12-16

### Bug Fixes

- Publish computer signing keys in the CompozyOS Cloud directory (#2291)
- Show only operator messages in the session message trail (#2290)
- Prevent stale Swarm wakes and clarify notification outcomes (#2305)
- Gate provider usage settings on active profile and wait for upgrade stream effect (#2310)
- Eliminate globaldb migration semaphore starvation and split monolithic reopen test (#2309)
- Eliminate Playwright E2E races in Loops Suspense, rail resize, upgrade toast, and runtime slider (#2312)
- Revalidate remote host commit checks across benign epoch advances (#2311)
- Prevent MCP catalog poll lockout and stale hosted list cache (#2307)
- Ignore non-ACP lifecycle events in Goal terminal proof and isolate restart subtest (#2315)

### Features

- Pause for required decisions and collect session questionnaires (#2302)

### Performance Improvements

- Resolve daemon CPU saturation, heap retention, telemetry DB bloat, and UI fetch storms (#2299)
- Defer secondary Loop views when opening the catalog in a split (#2304)
- Share Storybook dev servers across pure-Storybook E2E specs (#2317)
- Fast-path at-head sqlite migration and globaldb opens (#2316)

### Testing

- Speed up slowest web and desktop Vitest suites without dropping coverage (#2314)
