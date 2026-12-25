export type Harness = "AGY" | "Claude" | "Codex" | "Gemini";

export type ToolOutcome =
  | "running"
  | "completed"
  | "failed"
  | "declined"
  | "timed_out"
  | "canceled";

export type ToolCategory =
  | "read"
  | "write"
  | "edit"
  | "move"
  | "delete"
  | "execute"
  | "terminal"
  | "search"
  | "list"
  | "toolSearch"
  | "fetch"
  | "browser"
  | "subagent"
  | "session"
  | "swarm"
  | "worktree"
  | "monitor"
  | "skill"
  | "todo"
  | "notify"
  | "clarify"
  | "mcp"
  | "extension"
  | "other";

export interface SearchFile {
  path: string;
  lines: readonly { number: number; text: string }[];
}

export interface DiscoveredTool {
  name: string;
  displayName: string;
  server: string;
}

export interface PlanItem {
  text: string;
  status: "done" | "inProgress" | "pending";
}

export interface ToolFixture {
  id: string;
  toolName: string;
  category: ToolCategory;
  outcome: ToolOutcome;
  target?: string;
  input?: Record<string, unknown>;
  output?: string;
  error?: string;
  command?: string;
  cwd?: string;
  durationMs?: number;
  exitCode?: number;
  firstLine?: number;
  diff?: { added: number; removed: number };
  queries?: readonly string[];
  scope?: string;
  matches?: readonly SearchFile[];
  items?: readonly string[];
  tools?: readonly DiscoveredTool[];
  steps?: readonly ToolFixture[];
  todos?: readonly PlanItem[];
  pageTitle?: string;
  httpStatus?: number;
  absorbed?: boolean;
  // Only the fixture producer knows whether the cache path is outside the workspace.
  visibility?: "internal" | "visible";
  server?: string;
  friendlyVerb?: string;
  intent?: "list" | "search" | "toolSearch";
  origin?: string;
}

export interface ThoughtFixture {
  id: string;
  thought: string;
}

export type WorkEntry = ToolFixture | ThoughtFixture;

export interface PermissionFixture {
  id: string;
  tool_call_id?: string;
  provider_tool_call_id?: string;
  subject: string;
  decision: "allow-once" | "allow-always" | "reject-once" | "reject-always" | "canceled";
  resolved_by: "policy" | "rule" | "user" | "operator" | "timeout";
  minutesAgo: number;
}
