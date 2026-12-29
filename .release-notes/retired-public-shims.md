---
title: Update notification relays, window clients and extensions
type: breaking
---

- Use a notification relay that accepts `expires_at`. The daemon no longer retries a rejected notification without its deadline.
- Remove `deprecations` from parsers for window command previews and results. HTTP and UDS now omit this field.
- Register each SDK hook with `extension.Hook` in Go or `extension.hook` in TypeScript.
  The build rejects declarations without a handler.
- By default, `sessions/events` returns the latest 200 matching events.
  For the full history, start with `forward: true`, `limit: 200` and `offset: 0`.
  Use the last sequence on each page as the next `offset`.
