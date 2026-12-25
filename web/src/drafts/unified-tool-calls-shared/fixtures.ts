import type { Harness, PermissionFixture, ToolFixture } from "./types";

export { brandMcpCalls, compozyNativeCalls } from "./fixtures-native";

const path = "content/lab/fala.txt";
const server = "pedronauck_app";
const command = "git status --short";
const cwd = "~/content";
const python = "python3 scripts/export_duration.py \\\n  content/lab/fala.txt";
const agenda = `{
  "id": "post_029",
  "status": "scheduled",
  "scheduled_at": "2026-12-21T12:00:00Z"
}`;
const patch = `@@ -74,7 +74,15 @@ func handlePermission(request Request) Decision {
     decision := request.Decision
-    actor := "operator"
-    if request.Automatic {
-        actor = "policy"
-    }
+    actor := request.ResolvedBy
+    if actor == "" {
+        actor = "operator"
+    }
+
+    if request.Expired {
+        return Decision{
+            Actor: "timeout",
+            Action: Canceled,
+        }
+    }
+
     return resolvePermission(decision, actor)
 }`;
const directory = [
  "captions/",
  "exports/",
  "agenda.json",
  "agentes.txt",
  "automacao.txt",
  "contexto.txt",
  "fala.txt",
  "fluxos.txt",
  "galeria.txt",
  "memoria.txt",
  "repositorio.txt",
  "revisao.txt",
  "terminal.txt",
  "teste.txt",
];
const grep = 'rg -n -F -e "duration" -e "fala.txt" content/lab/';
const matches = [
  {
    path: "content/lab/exports/manifest.json",
    lines: [
      { number: 8, text: '  "source": "content/lab/fala.txt",' },
      { number: 9, text: '  "duration": null,' },
    ],
  },
  {
    path: "content/lab/captions/index.ts",
    lines: [
      { number: 16, text: 'const script = await readScript("fala.txt")' },
      { number: 23, text: "const seconds = script.duration ?? 0" },
    ],
  },
];
const tools = [
  { name: "content_list_posts", displayName: "List scheduled posts", server },
  { name: "content_get_post", displayName: "Get post", server },
  { name: "content_schedule_post", displayName: "Schedule post", server },
];

const nativeSearch = {
  id: "agy-search",
  toolName: "compozy__tool_search",
  category: "mcp",
  intent: "toolSearch",
  outcome: "completed",
  target: "schedule post",
  origin: "CompozyOS",
  input: {
    ServerName: "compozy-hosted-tools",
    ToolName: "compozy__tool_search",
    Arguments: { query: "schedule post" },
  },
  tools,
  output: JSON.stringify(tools),
} satisfies ToolFixture;

const listPosts = {
  id: "agy-list",
  toolName: "mcp__pedronauck_app__content_list_posts",
  category: "mcp",
  outcome: "completed",
  server,
  friendlyVerb: "List scheduled posts",
  target: "scheduled",
  input: {
    ServerName: server,
    ToolName: "content_list_posts",
    Arguments: { status: "scheduled", limit: 24 },
  },
  output: "24 scheduled posts · 2026-12-21 – 2027-01-13",
} satisfies ToolFixture;

export const calls = {
  read: {
    id: "agy-read",
    category: "read",
    outcome: "completed",
    toolName: "read_file",
    target: path,
    input: { Path: path },
    firstLine: 1,
    output: `A diferença entre um rascunho e uma publicação está no agendamento.
O roteiro está escrito. A legenda também.

Agora abra a agenda de amanhã.
Confirme o horário antes de exportar o vídeo.
O primeiro post entra às nove.`,
  },
  write: {
    id: "write",
    category: "write",
    outcome: "completed",
    toolName: "Write",
    target: "content/lab/agenda.json",
    input: { file_path: "content/lab/agenda.json", content: agenda },
  },
  edit: {
    id: "edit",
    category: "edit",
    outcome: "completed",
    toolName: "Edit",
    target: "internal/acp/handlers.go",
    input: { file_path: "internal/acp/handlers.go" },
    diff: { added: 12, removed: 4 },
    output: patch,
  },
  move: {
    id: "move",
    category: "move",
    outcome: "completed",
    toolName: "move_file",
    target: "content/lab/draft.txt → content/lab/fala.txt",
    input: { source: "content/lab/draft.txt", destination: path },
  },
  delete: {
    id: "delete",
    category: "delete",
    outcome: "completed",
    toolName: "delete_file",
    target: "tmp/cache.json",
    input: { path: "tmp/cache.json" },
  },
  git: {
    id: "agy-status",
    category: "execute",
    outcome: "completed",
    toolName: "run_command",
    target: command,
    command,
    cwd,
    durationMs: 38,
    exitCode: 0,
    input: { CommandLine: command, Cwd: cwd },
    output: " M content/lab/fala.txt\n?? content/lab/agenda.json",
  },
  ls: {
    id: "agy-ls",
    category: "execute",
    intent: "list",
    outcome: "completed",
    toolName: "run_command",
    command: "ls -1p content/lab",
    input: { CommandLine: "ls -1p content/lab" },
    target: "content/lab/",
    items: directory,
    output: directory.join("\n"),
  },
  search: {
    id: "rg",
    category: "execute",
    intent: "search",
    outcome: "completed",
    toolName: "Bash",
    command: grep,
    target: "duration, fala.txt",
    queries: ["duration", "fala.txt"],
    scope: "content/lab/",
    matches,
    input: { command: grep },
    output: matches
      .flatMap(file => file.lines.map(line => `${file.path}:${line.number}:${line.text}`))
      .join("\n"),
  },
  fetch: {
    id: "fetch",
    category: "fetch",
    outcome: "completed",
    toolName: "WebFetch",
    target: "https://pedronauck.com",
    input: { url: "https://pedronauck.com" },
    pageTitle: "Pedro Nauck",
    httpStatus: 200,
    output: "Pedro Nauck · Engenharia de software e inteligência artificial",
  },
  failedShell: {
    id: "agy-python",
    category: "execute",
    outcome: "failed",
    toolName: "run_command",
    target: "python3 scripts/export_duration.py",
    command: python,
    cwd,
    durationMs: 420,
    input: { CommandLine: python, Cwd: cwd },
    exitCode: 1,
    output: "Reading content/lab/fala.txt\n342 words",
    error: "fala.txt: missing duration\nExport aborted. Set duration before publishing.",
  },
  toolSearch: nativeSearch,
  exportRunning: {
    id: "export-live",
    category: "other",
    outcome: "running",
    toolName: "compozy__session_export",
    target: "sess-content",
    origin: "CompozyOS",
    input: { session_id: "sess-content", format: "json" },
  },
  exportDone: {
    id: "export-done",
    category: "other",
    outcome: "completed",
    toolName: "compozy__session_export",
    target: "sess-content",
    origin: "CompozyOS",
    input: { session_id: "sess-content", format: "md" },
    output: "exports/sess-content.md",
  },
  listPosts,
  plainList: { ...listPosts, id: "plain-list", friendlyVerb: undefined },
  getPost: {
    id: "agy-get",
    category: "mcp",
    outcome: "completed",
    toolName: "mcp__pedronauck_app__content_get_post",
    server,
    target: "post_029",
    input: { ServerName: server, ToolName: "content_get_post", Arguments: { id: "post_029" } },
    output: '{"id":"post_029","status":"scheduled","scheduled_at":"2026-12-21T12:00:00Z"}',
  },
  extension: {
    id: "add-editor",
    category: "extension",
    outcome: "completed",
    toolName: "ext__swarm__add",
    friendlyVerb: "Add swarm member",
    target: "editor",
    origin: "Swarm",
    server: "swarm",
    input: { name: "editor", role: "reviewer" },
    output: "editor · active",
  },
  redacted: {
    ...nativeSearch,
    id: "search-redacted",
    target: "[REDACTED]",
    input: { query: "[REDACTED]" },
    tools: [],
    output: "[]",
  },
  suppressed: {
    id: "no-preview",
    category: "mcp",
    outcome: "completed",
    toolName: "mcp__pedronauck_app__content_get_post",
    server,
    friendlyVerb: "Read private draft",
    input: { id: "draft_030" },
    output: '{"status":"draft"}',
  },
  declined: {
    id: "deny-publish",
    category: "mcp",
    outcome: "declined",
    toolName: "mcp__pedronauck_app__content_publish_post",
    server,
    friendlyVerb: "Publish post",
    target: "post_029",
    input: { id: "post_029", channel: "instagram" },
    output: '{"error":{"reason_codes":["policy_denied"]}}',
  },
  timedOut: {
    id: "timeout",
    category: "delete",
    outcome: "timed_out",
    toolName: "delete_file",
    target: "content/lab/agenda.json",
    input: { Path: "content/lab/agenda.json", recursive: false },
  },
  canceled: {
    id: "stop",
    category: "execute",
    outcome: "canceled",
    toolName: "Bash",
    command: "bun run export",
    target: "bun run export",
    input: { command: "bun run export" },
  },
  workspaceRead: {
    id: "fixture",
    category: "read",
    outcome: "completed",
    toolName: "read_file",
    target: "fixtures/mcp/compozy-hosted-tools/custom.json",
    input: { Path: "fixtures/mcp/compozy-hosted-tools/custom.json" },
    firstLine: 1,
    output: `{
  "name": "content_get_post",
  "inputSchema": {
    "type": "object",
    "required": ["id"],
    "properties": { "id": { "type": "string" } }
  }
}`,
  },
} satisfies Record<string, ToolFixture>;

export const harnessCalls: Record<Harness, readonly ToolFixture[]> = {
  AGY: [calls.read, calls.git, nativeSearch],
  Claude: [
    { ...calls.read, id: "claude-read", toolName: "Read", input: { file_path: path } },
    { ...calls.git, id: "claude-status", toolName: "Bash", input: { command } },
    {
      ...nativeSearch,
      id: "claude-search",
      input: {
        query: "schedule post",
        _meta: { claudeCode: { mcpServer: "compozy-hosted-tools" } },
      },
    },
  ],
  Codex: [
    { ...calls.read, id: "codex-read", toolName: "read_file", input: { path } },
    { ...calls.git, id: "codex-status", toolName: "exec_command", input: { cmd: command } },
    {
      ...nativeSearch,
      id: "codex-search",
      input: {
        server: "compozy-hosted-tools",
        tool: "compozy__tool_search",
        arguments: { query: "schedule post" },
      },
    },
  ],
  Gemini: [
    { ...calls.read, id: "gemini-read", toolName: "read_file", input: { file_path: path } },
    { ...calls.git, id: "gemini-status", toolName: "run_shell_command", input: { command } },
    { ...nativeSearch, id: "gemini-search", input: { query: "schedule post" } },
  ],
};

export const permissions = {
  matched: {
    id: "policy-1",
    tool_call_id: nativeSearch.id,
    subject: "compozy__tool_search",
    decision: "allow-once",
    resolved_by: "policy",
    minutesAgo: 9,
  },
  matchedHosted: {
    id: "rule-1",
    tool_call_id: "3ae923ae-e8b2-411d-8e7b-08144210e831",
    provider_tool_call_id: listPosts.id,
    subject: "content_list_posts",
    decision: "allow-always",
    resolved_by: "rule",
    minutesAgo: 8,
  },
  policy: {
    id: "policy-2",
    tool_call_id: "229753bc-ad76-4b10-b86a-48dbb6323b81",
    subject: "compozy__tool_search",
    decision: "allow-once",
    resolved_by: "policy",
    minutesAgo: 7,
  },
  rule: {
    id: "rule-2",
    tool_call_id: "81149fce-5bb5-40d3-abf5-15492d6b4954",
    subject: "content_get_post",
    decision: "allow-once",
    resolved_by: "rule",
    minutesAgo: 6,
  },
  manual: {
    id: "manual",
    tool_call_id: calls.write.id,
    subject: "content/lab/agenda.json",
    decision: "allow-once",
    resolved_by: "operator",
    minutesAgo: 5,
  },
  denied: {
    id: "denied",
    provider_tool_call_id: calls.declined.id,
    subject: "content_publish_post",
    decision: "reject-once",
    resolved_by: "policy",
    minutesAgo: 4,
  },
  timeout: {
    id: "expired",
    tool_call_id: calls.timedOut.id,
    subject: "content/lab/agenda.json",
    decision: "canceled",
    resolved_by: "timeout",
    minutesAgo: 3,
  },
  standalone: {
    id: "standalone",
    subject: "git push origin main",
    decision: "reject-once",
    resolved_by: "user",
    minutesAgo: 2,
  },
} satisfies Record<string, PermissionFixture>;

export const liveCalls: Record<
  "input-start" | "input-available" | "output-available",
  ToolFixture
> = {
  "input-start": {
    id: nativeSearch.id,
    toolName: nativeSearch.toolName,
    category: "mcp",
    intent: "toolSearch",
    origin: "CompozyOS",
    outcome: "running",
  },
  "input-available": { ...nativeSearch, outcome: "running", output: undefined, tools: undefined },
  "output-available": nativeSearch,
};
