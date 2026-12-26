# @compozy/client

A zero-dependency TypeScript client for applications built on CompozyOS. Supports Node 18+, Bun,
Deno, browsers, and edge runtimes. The daemon remains a separate service.

> Experimental in this release: names and shapes may change in the next release without a deprecation window. Pin the exact version.

```ts
import { Compozy } from "@compozy/client";

const compozy = await Compozy.connect();
const { workspace } = await compozy.workspaces.resolveWorkspace({ body: { path: process.cwd() } });
const { session } = await compozy.sessions.createSession({
  body: { workspace: workspace.id, agent_name: "general" },
});
const reply = await compozy.prompt({
  workspaceId: workspace.id,
  sessionId: session.id,
  message: "Summarize this repository.",
});
if (reply.kind === "stream") {
  for await (const chunk of reply.chunks) {
    if (chunk.type === "text-delta") process.stdout.write(chunk.delta);
  }
}
```

Node discovery checks `baseUrl`, `COMPOZY_URL`, the `daemon.json` in `home`/`COMPOZY_HOME`/`~/.compozy`,
then `http://127.0.0.1:2123`. Browsers default to `http://localhost:2123`. Pass `token` for an app token;
Node also reads `COMPOZY_APP_TOKEN`. Pass `signal` to cancel connection or startup.
By default, `start()` waits for the daemon to start or exit, even during migrations.
Set `timeoutMs` to limit this wait. An invalid explicit binary path stops startup.
A stream that stays open for 30 seconds resets the reconnect count even without data.
Use `attachments`, `browserAnnotations`, `runtime`, `inReplyTo`, `profile`, and `supersede` for scoped prompts.

With operator access, `client.tools.listTools()` returns `ToolsResponse` with full descriptors, including `input_schema`.
Filters without a view and `view: "full"` preserve that type.
`client.tools.listTools({ query: { view: "summary" } })` returns `ToolSummariesResponse` without tool schemas.
If the view comes from a variable that permits both values, check for `input_schema` before reading it.

Use `promptResponse()` in a server route to forward the AI SDK UI message stream unchanged. Read
other SSE operations through `events(operationId, options)`, which reconnects with `Last-Event-ID`
after network or server failures. Client errors stop immediately; 20 consecutive failures stop the
stream. Aborting a prompt stops reading without canceling the daemon's turn.

Prompt helpers generate a command identity when `idempotencyKey` is omitted. Supply the same key
when retrying the same input to preserve its message identity and replay the daemon's receipt.

The Node-only `@compozy/client/node` entry adds `Compozy.start({ home })` and
`close({ stopDaemon: true })`. It only stops the daemon this instance started while the same home
still names the owned process. Shutdown signals the retained child handle and waits for its exit,
so a daemon that replaces it cannot become the stop target. The main browser entry contains no Node modules.

Generated resource methods cover JSON operations. Exported `paths`, `operations`, `components`, and
`Operation*` helpers also work with other HTTP clients. There is no dependency on React or `ai`.

See [Build an app](https://compozy.com/docs/apps), [chat UI](https://compozy.com/docs/apps/chat-ui), and
[browser access](https://compozy.com/docs/apps/browser) for tutorials and API reference samples.
