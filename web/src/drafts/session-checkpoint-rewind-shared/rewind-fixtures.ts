/**
 * Session shell, sidebar, transcript turns, and open approval fixtures for
 * `session-checkpoint-rewind-01-thread`. Re-exports preview/picker fixtures
 * from `rewind-preview-fixtures.ts` so callers keep one cohesive fixture module.
 */
import type { PermissionRequest } from "@compozy/client-core";
import type { ChangedFileEntry } from "@/components/assistant-ui/session-timeline.logic";
import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import type { TerminalExecPermission } from "@/systems/terminal/lib/terminal-permission";

import { DISCARDED_PROMPT_TEXT } from "./rewind-preview-fixtures";

export {
  CHECKPOINTS_PAGE_1,
  CHECKPOINTS_PAGE_2,
  CHECKPOINTS_TOTAL_VOLUME,
  CORE_RESTORE_FILES,
  DISCARDED_PROMPT_TEXT,
  PREVIEW_FILES_AND_CONVERSATION,
  PREVIEW_HEAD_MOVED_LARGE,
  PREVIEW_HIDDEN_CONFLICT,
  PREVIEW_QUEUED_BLOCKED,
  PREVIEW_SHARED_WORKSPACE,
  PREVIEW_STOP_AND_REWIND,
  REWIND_PLAN_CHANGED_ERROR,
  REWIND_QUEUED_MESSAGES,
} from "./rewind-preview-fixtures";

export const REWIND_SESSION_ID = "sess-a1b2c3d4";
export const REWIND_SESSION_TITLE = "Audit slow queries in sessiondb";
export const REWIND_PROJECT = "compozy";
export const REWIND_BRANCH = "feat/session-pagination";

export interface RewindUserAttachment {
  id: string;
  filename: string;
  extension: string;
  sizeLabel: string;
}

export interface RewindToolItem {
  id: string;
  kind: "read" | "run" | "edit";
  verb: string;
  object: string;
  status: "success" | "running";
  additions?: number;
  deletions?: number;
}

export type RewindThreadTurn =
  | {
      id: string;
      role: "user";
      checkpointIndex: number;
      timestampLabel: string;
      text: string;
      attachments?: readonly RewindUserAttachment[];
    }
  | {
      id: string;
      role: "agent";
      worked?: string;
      tools?: readonly RewindToolItem[];
      changedFiles?: {
        additions: number;
        deletions: number;
        files: readonly ChangedFileEntry[];
        defaultExpanded?: boolean;
      };
      text: string;
    };

export function rewindSessionRow(
  state: RemoteSessionRowEntry["state"] = "done"
): RemoteSessionRowEntry {
  return {
    id: REWIND_SESSION_ID,
    title: REWIND_SESSION_TITLE,
    computerId: "local",
    computerName: "This computer",
    isLocal: true,
    project: REWIND_PROJECT,
    agent: "general",
    model: "Opus 5.5",
    state,
    column: state === "running" ? "in_progress" : "in_review",
    prNumber: 428,
    updatedLabel: "1m ago",
    iconKind: "laptop",
    platform: "darwin_arm64",
    provider: "claude",
    branch: REWIND_BRANCH,
    minutesAgo: 1,
  };
}

export function rewindSidebarSessions(
  active: RemoteSessionRowEntry,
  options?: { sharedConflict?: boolean }
): RemoteSessionRowEntry[] {
  const shared = options?.sharedConflict === true;
  return [
    active,
    {
      id: "sess-99887766",
      title: "Fix billing webhook",
      computerId: "local",
      computerName: "This computer",
      isLocal: true,
      project: REWIND_PROJECT,
      agent: "general",
      model: "Opus 5.5",
      state: shared ? "running" : "idle",
      column: shared ? "in_progress" : "done",
      updatedLabel: shared ? "now" : "18m ago",
      iconKind: "laptop",
      platform: "darwin_arm64",
      provider: "claude",
      branch: shared ? REWIND_BRANCH : "fix/billing-webhook",
      minutesAgo: shared ? 0 : 18,
    },
    {
      id: "sess-55443322",
      title: "Tighten command palette focus ring",
      computerId: "local",
      computerName: "This computer",
      isLocal: true,
      project: REWIND_PROJECT,
      agent: "general",
      model: "Sonnet 5",
      state: "done",
      column: "in_review",
      prNumber: 425,
      updatedLabel: "42m ago",
      iconKind: "laptop",
      platform: "darwin_arm64",
      provider: "claude",
      branch: "fix/palette-focus",
      minutesAgo: 42,
    },
    {
      id: "sess-22110099",
      title: "Trim cold start on session index",
      computerId: "local",
      computerName: "This computer",
      isLocal: true,
      project: "api",
      agent: "general",
      model: "GPT-6 Astra",
      state: "idle",
      column: "done",
      updatedLabel: "2h ago",
      iconKind: "laptop",
      platform: "darwin_arm64",
      provider: "codex",
      branch: "perf/session-index",
      minutesAgo: 120,
    },
  ];
}

const TURN_1_USER: RewindThreadTurn = {
  id: "msg-019a0001",
  role: "user",
  checkpointIndex: 1,
  timestampLabel: "14m ago",
  text: "Audit slow queries in sessiondb and point out missing indexes.",
};

const TURN_1_AGENT: RewindThreadTurn = {
  id: "resp-019a0001",
  role: "agent",
  worked: "Worked for 4.1s",
  tools: [
    {
      id: "t1-read",
      kind: "read",
      verb: "Read",
      object: "internal/store/sessiondb/queries.sql",
      status: "success",
    },
    {
      id: "t1-explain",
      kind: "run",
      verb: "Ran",
      object: "sqlite3 :memory: '.read explain.sql'",
      status: "success",
    },
  ],
  text: "`ListActiveTranscriptEntries` scans the full `events` table because `(archived, sequence)` has no covering index. Drop your `EXPLAIN QUERY PLAN` output if you want me to verify the production table layout first.",
};

const TURN_2_USER: RewindThreadTurn = {
  id: "msg-019a0002",
  role: "user",
  checkpointIndex: 2,
  timestampLabel: "9m ago",
  text: "",
  attachments: [
    {
      id: "att-explain-plan",
      filename: "explain-plan.sql",
      extension: "SQL",
      sizeLabel: "4.2 KB",
    },
  ],
};

const TURN_2_AGENT: RewindThreadTurn = {
  id: "resp-019a0002",
  role: "agent",
  worked: "Worked for 5.4s",
  changedFiles: {
    additions: 42,
    deletions: 10,
    files: [
      { path: "internal/store/sessiondb/queries.sql", additions: 18, deletions: 4 },
      { path: "internal/store/sessiondb/index.go", additions: 24, deletions: 6 },
    ],
  },
  text: "Added the composite index `(archived, sequence DESC)` and updated the cursor predicate. Median scan dropped from 41 ms to 1.4 ms on 25,000 events.",
};

const TURN_3_USER: RewindThreadTurn = {
  id: "msg-019a0003",
  role: "user",
  checkpointIndex: 3,
  timestampLabel: "3m ago",
  text: DISCARDED_PROMPT_TEXT,
};

const TURN_3_AGENT: RewindThreadTurn = {
  id: "resp-019a0003",
  role: "agent",
  worked: "Worked for 7.8s",
  changedFiles: {
    additions: 58,
    deletions: 44,
    defaultExpanded: true,
    files: [
      { path: "packages/ui/src/tokens.css", additions: 18, deletions: 4 },
      { path: "internal/api/auth.go", additions: 9, deletions: 12 },
      { path: "web/src/dark-overrides.css", additions: 31, deletions: 0 },
      { path: "internal/api/legacy-middleware.go", additions: 0, deletions: 28 },
    ],
  },
  text: "Added the dark-mode override variables, replaced the legacy middleware handler with token-scoped checks, and removed `legacy-middleware.go`.",
};

const TURN_4_USER: RewindThreadTurn = {
  id: "msg-019a0004",
  role: "user",
  checkpointIndex: 4,
  timestampLabel: "1m ago",
  text: "Also update the token tests to assert the dark overrides.",
};

const TURN_4_AGENT_SETTLED: RewindThreadTurn = {
  id: "resp-019a0004",
  role: "agent",
  worked: "Worked for 2.9s",
  changedFiles: {
    additions: 14,
    deletions: 3,
    files: [{ path: "web/src/tokens.test.ts", additions: 14, deletions: 3 }],
  },
  text: "Updated `web/src/tokens.test.ts` with dark theme assertions. All 12 assertions pass.",
};

const TURN_4_AGENT_STREAMING: RewindThreadTurn = {
  id: "resp-019a0004-live",
  role: "agent",
  tools: [
    {
      id: "t4-vitest",
      kind: "run",
      verb: "Running",
      object: "bunx vitest run web/src/tokens.test.ts",
      status: "running",
    },
  ],
  text: "Updating the dark-mode assertions and preparing to commit the auth middleware changes…",
};

/** Full 4-turn idle transcript before rewinding back to checkpoint #3. */
export const REWIND_TURNS_IDLE: readonly RewindThreadTurn[] = [
  TURN_1_USER,
  TURN_1_AGENT,
  TURN_2_USER,
  TURN_2_AGENT,
  TURN_3_USER,
  TURN_3_AGENT,
  TURN_4_USER,
  TURN_4_AGENT_SETTLED,
];

/** Active streaming turn with an open approval prompt waiting on the operator. */
export const REWIND_TURNS_STREAMING: readonly RewindThreadTurn[] = [
  TURN_1_USER,
  TURN_1_AGENT,
  TURN_2_USER,
  TURN_2_AGENT,
  TURN_3_USER,
  TURN_3_AGENT,
  TURN_4_USER,
  TURN_4_AGENT_STREAMING,
];

/** Surviving 2-turn transcript right after rewinding to before checkpoint #3. */
export const REWIND_TURNS_AFTER_CUT: readonly RewindThreadTurn[] = [
  TURN_1_USER,
  TURN_1_AGENT,
  TURN_2_USER,
  TURN_2_AGENT,
];

export const REWIND_OPEN_PERMISSION: PermissionRequest = {
  requestId: "perm-rewind-git-commit",
  toolCallId: "tc-git-commit",
  toolName: "compozy__terminal_exec",
  toolId: "compozy__terminal_exec",
  action: "terminal_exec",
  resource: "git commit",
  toolInput: {
    command: "git",
    args: ["commit", "-m", "feat: dark token overrides and auth middleware"],
  },
  timestamp: "2026-12-17T19:46:30Z",
};

export const REWIND_OPEN_PERMISSION_DETAIL: TerminalExecPermission = {
  kind: "exec",
  command: 'git commit -m "feat: dark token overrides and auth middleware"',
  cwd: "/Users/pedro/.compozy/worktrees/compozy/feat-session-pagination",
  terminalId: null,
  risk: "ordinary",
  parameters: [],
};
