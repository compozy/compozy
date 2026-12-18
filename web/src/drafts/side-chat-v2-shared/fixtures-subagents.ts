import type { SubagentView } from "@/systems/session/components/subagents/types";
import type { PermissionRequest } from "@/systems/session/types";

import type { SideChatSubagentRecord } from "./types";

const DELEGATED_SUBAGENT_PERMISSION: PermissionRequest = {
  requestId: "perm-side-sub-01",
  toolId: "compozy__terminal_exec",
  toolName: "terminal_exec",
  action: "exec",
  resource: "sqlite3 .compozy/global.db 'EXPLAIN QUERY PLAN SELECT ...'",
  toolInput: {
    command: "sqlite3",
    args: [
      ".compozy/global.db",
      "EXPLAIN QUERY PLAN SELECT id, updated_at FROM ledger_entries WHERE invoice_id = ? ORDER BY created_at DESC LIMIT 50;",
    ],
  },
  decisionOptions: ["allow-once", "allow-always", "reject-once", "reject-always"],
} as unknown as PermissionRequest;

const DELEGATED_SUBAGENT_VIEW: SubagentView = {
  id: "sub-lock-audit",
  parent_session_id: "sess-side-lock-order",
  child_session_id: "sess-child-lock-audit",
  title: "Verify EXPLAIN QUERY PLAN on composite index",
  role: "SQLite Analyst",
  status: "waiting",
  origin: "delegated",
  work_state: "working",
  child_activity: "working",
  progress: "Waiting for permission to run sqlite3 EXPLAIN QUERY PLAN",
  result_preview: "",
  error: null,
  delivery: "pending",
  runtime: {
    agent: "sql-analyst",
    provider: "codex",
    model: "gpt-6-astra",
    reasoning_effort: "high",
    acp_session_id: "acp-sub-01",
  },
  started_at: "2026-12-18T15:16:00Z",
  settled_at: null,
  updated_at: "2026-12-18T15:19:40Z",
  created_at: "2026-12-18T15:16:00Z",
  usage: { tool_uses: 7, total_tokens: 14_200 },
} as unknown as SubagentView;

const DELEGATED_SUBAGENT_DONE_VIEW: SubagentView = {
  id: "sub-migration-check",
  parent_session_id: "sess-side-lock-order",
  child_session_id: "sess-child-migration-check",
  title: "Scan globaldb callers for session_derivations",
  role: "Code Reviewer",
  status: "completed",
  origin: "delegated",
  work_state: "result_available",
  child_activity: "idle",
  progress: "",
  result_preview: "Found 4 query call sites; all filter promoted_at IS NULL cleanly.",
  result:
    "Checked `global_db_session_side.go`, `global_db_session_replacement.go`, and `queries/session_derivation.sql`. All four query sites safely handle nullable `promoted_at`.",
  error: null,
  delivery: "delivered",
  runtime: {
    agent: "reviewer",
    provider: "claude",
    model: "claude-sonnet-5-5",
    reasoning_effort: "medium",
    acp_session_id: "acp-sub-02",
  },
  started_at: "2026-12-18T15:12:00Z",
  settled_at: "2026-12-18T15:14:18Z",
  updated_at: "2026-12-18T15:14:18Z",
  created_at: "2026-12-18T15:12:00Z",
  usage: { tool_uses: 11, total_tokens: 19_650 },
} as unknown as SubagentView;

const NATIVE_SUBAGENT_VIEW: SubagentView = {
  id: "sub-native-explore",
  parent_session_id: "sess-side-backfill",
  child_session_id: null,
  title: "Map WAL checkpoint contention across store tests",
  role: "Explore",
  status: "running",
  origin: "provider_native",
  progress: "Reading internal/store/globaldb/global_db_session_side.go",
  result_preview: "",
  error: null,
  delivery: "pending",
  runtime: {
    agent: "general",
    provider: "claude",
    model: "claude-sonnet-5-5",
    reasoning_effort: "medium",
    acp_session_id: null,
  },
  started_at: "2026-12-18T15:17:10Z",
  settled_at: null,
  updated_at: "2026-12-18T15:20:05Z",
  created_at: "2026-12-18T15:17:10Z",
  usage: { tool_uses: 16, total_tokens: 22_410 },
} as unknown as SubagentView;

export const DELEGATED_SUBAGENT_RECORDS: readonly SideChatSubagentRecord[] = [
  {
    view: DELEGATED_SUBAGENT_VIEW,
    pendingPermission: DELEGATED_SUBAGENT_PERMISSION,
    pendingClarification: {
      id: "clarify-sub-01",
      question: "Compare against the 50k-row staging snapshot too?",
      description: "Adds ~4 seconds to the query plan check using the read-only fixture DB.",
      options: [
        {
          id: "yes-staging",
          label: "Yes, include 50k-row snapshot",
          detail: "Verifies composite index selectivity at scale.",
          recommended: true,
        },
        {
          id: "local-only",
          label: "Local dev DB only",
          detail: "Fastest check against current schema.",
        },
      ],
      answeredOptionId: null,
    },
    messages: [
      {
        id: "sub-msg-1",
        role: "user",
        text: "Verify whether `(invoice_id, created_at DESC)` eliminates the temporary B-tree sort on `ledger_entries` before we enable dual-read.",
        timestamp: "12:16",
      },
      {
        id: "sub-msg-2",
        role: "assistant",
        text: "I inspected `internal/store/globaldb/schema/definitions/20_sessions.sql` and prepared a read-only `EXPLAIN QUERY PLAN` check. Waiting for permission to run `sqlite3` against the local database.",
        timestamp: "12:17",
      },
    ],
  },
  {
    view: DELEGATED_SUBAGENT_DONE_VIEW,
    pendingPermission: null,
    pendingClarification: null,
    messages: [
      {
        id: "sub-done-1",
        role: "user",
        text: "Scan every globaldb query reading `session_derivations` to confirm `promoted_at IS NULL` coverage.",
        timestamp: "12:12",
      },
      {
        id: "sub-done-2",
        role: "assistant",
        text: "Checked all 4 query sites (`sessionSideHiddenIDs`, `GetSessionSideAncestry`, `ListSessionSides`, `ListSessionSidesForLifecycle`). Every active-side filter cleanly guards `promoted_at IS NULL` without altering legacy provenance rows.",
        timestamp: "12:14",
      },
    ],
  },
];

export const NATIVE_SUBAGENT_RECORDS: readonly SideChatSubagentRecord[] = [
  {
    view: NATIVE_SUBAGENT_VIEW,
    pendingPermission: null,
    pendingClarification: null,
    messages: [],
    observedSteps: [
      {
        id: "obs-1",
        tool: "grep_search",
        detail: "Searched `PRAGMA busy_timeout` across internal/store/globaldb (6 matches)",
        status: "done",
      },
      {
        id: "obs-2",
        tool: "read_file",
        detail: "Read internal/store/globaldb/global_db_session_side.go (lines 1–142)",
        status: "done",
      },
      {
        id: "obs-3",
        tool: "read_file",
        detail: "Inspecting internal/store/globaldb/global_db_session_replacement.go",
        status: "running",
      },
    ],
  },
];
