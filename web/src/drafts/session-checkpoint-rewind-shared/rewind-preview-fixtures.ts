/**
 * Rewind preview, file diff, error recovery, and `/rewind` checkpoint picker
 * fixtures for `session-checkpoint-rewind-01-thread`.
 */
import type {
  RewindFileChange,
  SessionCheckpointItem,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "@/systems/session/lib/session-rewind-types";

export const DISCARDED_PROMPT_TEXT =
  "Add the dark-mode token overrides and rewrite the auth middleware.";

export const REWIND_QUEUED_MESSAGES = [
  {
    id: "q-1",
    position: 1,
    text: "Run go test ./internal/api/... once the token assertions finish.",
  },
  {
    id: "q-2",
    position: 2,
    text: "Summarize the middleware changes for the PR description.",
  },
] as const;

export const CORE_RESTORE_FILES: readonly RewindFileChange[] = [
  { path: "packages/ui/src/tokens.css", action: "modified", insertions: 4, deletions: 18 },
  { path: "internal/api/auth.go", action: "modified", insertions: 12, deletions: 9 },
  { path: "web/src/dark-overrides.css", action: "deleted", insertions: 0, deletions: 31 },
  { path: "internal/api/legacy-middleware.go", action: "created", insertions: 28, deletions: 0 },
];

export const PREVIEW_FILES_AND_CONVERSATION: SessionRewindPreview = {
  targetMessageId: "msg-019a0003",
  targetCheckpointIndex: 3,
  targetCreatedAtLabel: "3m ago",
  targetPromptPreview: DISCARDED_PROMPT_TEXT,
  targetAttachmentCount: 0,
  discardedTurns: 2,
  discardedMessages: 4,
  activeTurnRunning: false,
  hasOpenDecision: false,
  pendingInputs: 0,
  fileRestoreEligible: true,
  fileRestoreIneligibleReason: "",
  hasHiddenConflicts: false,
  conflictingSessions: [],
  headMoved: false,
  checkpointHeadSha: "a1b2c3d",
  currentHeadSha: "a1b2c3d",
  filesToRestore: CORE_RESTORE_FILES,
  filesTruncated: false,
  totalFilesToRestore: 4,
};

export const PREVIEW_STOP_AND_REWIND: SessionRewindPreview = {
  ...PREVIEW_FILES_AND_CONVERSATION,
  activeTurnRunning: true,
  hasOpenDecision: true,
};

export const PREVIEW_SHARED_WORKSPACE: SessionRewindPreview = {
  ...PREVIEW_FILES_AND_CONVERSATION,
  fileRestoreEligible: false,
  fileRestoreIneligibleReason: "shared_workspace",
  hasHiddenConflicts: false,
  conflictingSessions: [
    { sessionId: "sess-99887766", title: "Fix billing webhook", state: "active" },
  ],
  filesToRestore: [],
  totalFilesToRestore: 0,
};

export const PREVIEW_HIDDEN_CONFLICT: SessionRewindPreview = {
  ...PREVIEW_FILES_AND_CONVERSATION,
  fileRestoreEligible: false,
  fileRestoreIneligibleReason: "shared_workspace",
  hasHiddenConflicts: true,
  conflictingSessions: [],
  filesToRestore: [],
  totalFilesToRestore: 0,
};

const LARGE_FILE_PAGE_SAMPLE: readonly RewindFileChange[] = [
  ...CORE_RESTORE_FILES,
  { path: "web/src/tokens.test.ts", action: "modified", insertions: 3, deletions: 14 },
  {
    path: "packages/ui/src/tokens.generated.css",
    action: "modified",
    insertions: 84,
    deletions: 112,
  },
  { path: "packages/ui/DESIGN.md", action: "modified", insertions: 19, deletions: 27 },
  {
    path: "sdk/typescript/src/generated/types.gen.ts",
    action: "modified",
    insertions: 46,
    deletions: 62,
  },
  { path: "sdk/go/client/types_gen.go", action: "modified", insertions: 31, deletions: 49 },
  {
    path: "web/src/systems/session/components/theme-overrides.css",
    action: "deleted",
    insertions: 0,
    deletions: 54,
  },
  { path: "internal/api/middleware_chain.go", action: "modified", insertions: 17, deletions: 23 },
  {
    path: "internal/api/middleware_chain_test.go",
    action: "modified",
    insertions: 22,
    deletions: 38,
  },
];

const LARGE_FILE_REMAINING_SAMPLE: readonly RewindFileChange[] = [
  {
    path: "web/src/systems/os/theme/dark-tokens.ts",
    action: "deleted",
    insertions: 0,
    deletions: 41,
  },
  {
    path: "web/src/systems/os/theme/surface-map.ts",
    action: "modified",
    insertions: 9,
    deletions: 15,
  },
  { path: "internal/api/auth_audit.go", action: "modified", insertions: 6, deletions: 11 },
  { path: "docs/qa/scenarios/session-theme.md", action: "deleted", insertions: 0, deletions: 29 },
  {
    path: "packages/ui/src/components/button-variants.ts",
    action: "modified",
    insertions: 4,
    deletions: 8,
  },
  {
    path: "packages/ui/src/components/alert-variants.ts",
    action: "modified",
    insertions: 3,
    deletions: 6,
  },
];

export const PREVIEW_HEAD_MOVED_LARGE: SessionRewindPreview = {
  ...PREVIEW_FILES_AND_CONVERSATION,
  headMoved: true,
  checkpointHeadSha: "a1b2c3d",
  currentHeadSha: "8f4e21a",
  filesToRestore: LARGE_FILE_PAGE_SAMPLE,
  remainingFiles: LARGE_FILE_REMAINING_SAMPLE,
  filesTruncated: true,
  totalFilesToRestore: 218,
};

export const PREVIEW_QUEUED_BLOCKED: SessionRewindPreview = {
  ...PREVIEW_FILES_AND_CONVERSATION,
  activeTurnRunning: true,
  pendingInputs: REWIND_QUEUED_MESSAGES.length,
};

export const REWIND_PLAN_CHANGED_ERROR: SessionRewindErrorState = {
  code: "rewind_plan_changed",
  title: "Workspace files changed since the preview.",
  description:
    "Refresh the preview to inspect the updated file list before restoring, or switch to conversation only.",
  canSwitchToConversationOnly: true,
};

export const CHECKPOINTS_PAGE_1: readonly SessionCheckpointItem[] = [
  {
    messageId: "msg-019a0004",
    turnId: "turn-019a0004",
    checkpointIndex: 4,
    createdAtLabel: "1m ago",
    promptPreview: "Also update the token tests to assert the dark overrides.",
    attachmentCount: 0,
    fileState: "ready",
    filesChanged: 1,
    insertions: 14,
    deletions: 3,
  },
  {
    messageId: "msg-019a0003",
    turnId: "turn-019a0003",
    checkpointIndex: 3,
    createdAtLabel: "3m ago",
    promptPreview: DISCARDED_PROMPT_TEXT,
    attachmentCount: 0,
    fileState: "ready",
    filesChanged: 4,
    insertions: 58,
    deletions: 44,
  },
  {
    messageId: "msg-019a0002",
    turnId: "turn-019a0002",
    checkpointIndex: 2,
    createdAtLabel: "9m ago",
    promptPreview: "",
    attachmentCount: 1,
    fileState: "ready",
    filesChanged: 2,
    insertions: 42,
    deletions: 10,
  },
  {
    messageId: "msg-019a0001",
    turnId: "turn-019a0001",
    checkpointIndex: 1,
    createdAtLabel: "14m ago",
    promptPreview: "Audit slow queries in sessiondb and point out missing indexes.",
    attachmentCount: 0,
    fileState: "ready",
    filesChanged: 0,
    insertions: 0,
    deletions: 0,
  },
];

/** Older checkpoints loaded incrementally to prove 100+ turn scale and conversation-only rows. */
export const CHECKPOINTS_PAGE_2: readonly SessionCheckpointItem[] = [
  {
    messageId: "msg-019a0000-d",
    turnId: "turn-019a0000-d",
    checkpointIndex: 108,
    createdAtLabel: "32m ago",
    promptPreview: "Wait, keep the existing WAL pragma untouched while benchmarking.",
    attachmentCount: 0,
    fileState: "unavailable",
    unavailableReason: "mid_turn_boundary",
    filesChanged: 0,
    insertions: 0,
    deletions: 0,
  },
  {
    messageId: "msg-019a0000-c",
    turnId: "turn-019a0000-c",
    checkpointIndex: 107,
    createdAtLabel: "47m ago",
    promptPreview: "Profile ListSessions under 500 concurrent rows in SQLite.",
    attachmentCount: 0,
    fileState: "ready",
    filesChanged: 3,
    insertions: 64,
    deletions: 19,
  },
  {
    messageId: "msg-019a0000-b",
    turnId: "turn-019a0000-b",
    checkpointIndex: 106,
    createdAtLabel: "1h ago",
    promptPreview: "Compare cursor pagination against offset scans on sessiondb.",
    attachmentCount: 0,
    fileState: "pruned",
    filesChanged: 2,
    insertions: 28,
    deletions: 11,
  },
];

export const CHECKPOINTS_TOTAL_VOLUME = 112;
