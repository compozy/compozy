import type { Harness, PermissionFixture, ToolFixture } from "./types";

const path = "content/lab/fala.txt";
const server = "pedronauck_app";
const command = "git status --short";
const python = `python3 -c "
import sys
from pathlib import Path
script = Path('content/lab/fala.txt').read_text()
if 'duration=' not in script:
    print('fala.txt: missing duration', file=sys.stderr)
    sys.exit(1)"`;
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
  output: "pedronauck_app · content_list_posts\npedronauck_app · content_get_post",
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
    output: "A diferença entre um rascunho e uma publicação está no agendamento.",
  },
  write: {
    id: "write",
    category: "write",
    outcome: "completed",
    toolName: "Write",
    target: "content/lab/agenda.json",
    input: { file_path: "content/lab/agenda.json", content: '{"status":"scheduled"}' },
  },
  edit: {
    id: "edit",
    category: "edit",
    outcome: "completed",
    toolName: "Edit",
    target: "internal/acp/handlers.go",
    input: { file_path: "internal/acp/handlers.go" },
    diff: { added: 12, removed: 4 },
    output:
      "@@ handlePermission @@\n- return decision\n+ return resolvePermission(decision, actor)",
  },
  move: {
    id: "move",
    category: "move",
    outcome: "completed",
    toolName: "move_file",
    target: "old/path.ts → new/path.ts",
    input: { source: "old/path.ts", destination: "new/path.ts" },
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
    input: { CommandLine: command },
    output: " M content/lab/fala.txt\n?? content/lab/agenda.json",
  },
  ls: {
    id: "agy-ls",
    category: "execute",
    intent: "list",
    outcome: "completed",
    toolName: "run_command",
    command: "ls -la content/lab",
    input: { CommandLine: "ls -la content/lab" },
    target: "content/lab",
    output:
      "-rw-r--r--  1 pedro  staff  2541 Dec 19 18:42 fala.txt\n-rw-r--r--  1 pedro  staff    22 Dec 20 09:10 agenda.json",
  },
  search: {
    id: "rg",
    category: "execute",
    intent: "search",
    outcome: "completed",
    toolName: "Bash",
    command: "rg TODO src/ | head -n 20",
    target: "TODO in src/",
    input: { command: "rg TODO src/ | head -n 20" },
    output: "src/editor.ts:42:  // TODO verify duration before export",
  },
  fetch: {
    id: "fetch",
    category: "fetch",
    outcome: "completed",
    toolName: "WebFetch",
    target: "https://pedronauck.com",
    input: { url: "https://pedronauck.com" },
    output: "200 OK",
  },
  failedShell: {
    id: "agy-python",
    category: "execute",
    outcome: "failed",
    toolName: "run_command",
    target: 'python3 -c "…"',
    command: python,
    input: { CommandLine: python },
    exitCode: 1,
    error: "fala.txt: missing duration\nCommand exited with code 1",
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
    category: "mcp",
    outcome: "completed",
    toolName: "ext__swarm__add",
    friendlyVerb: "Add swarm member",
    target: "editor",
    origin: "Swarm",
    input: { name: "editor", role: "reviewer" },
    output: "editor · active",
  },
  redacted: {
    ...nativeSearch,
    id: "search-redacted",
    target: "[REDACTED]",
    input: { query: "[REDACTED]" },
    output: "0 matches",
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
    output: '{"name":"content_get_post"}',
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
  "input-available": { ...nativeSearch, outcome: "running", output: undefined },
  "output-available": nativeSearch,
};
