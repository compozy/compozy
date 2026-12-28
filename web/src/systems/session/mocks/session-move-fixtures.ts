/**
 * Fixtures for "Continue on another computer": the computers of one account seen from the
 * MacBook, the session "Fix flaky checkout spec" and what its move carries. Shared by the
 * session-machine-handoff prototypes and the views' stories.
 */
import type { StepProgressItem } from "@/systems/computers/components/step-progress-list";
import {
  COMPUTERS_PRO,
  LOCAL_COMPUTER,
  makeComputerFixture,
  type ComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import type { SessionDeriveCommittedChildModel } from "../hooks/use-session-derive-committed-child";
import type { SessionDerivePreviewView } from "../lib/session-derive-view";
import type {
  MoveChild,
  SessionMoveCapture,
  SessionMoveComputer,
  SessionMoveIgnoredFacts,
  SessionMoveNote,
  SessionMoveProfileOption,
  SessionMoveTargetRow,
  SessionMoveWriter,
  SessionReleaseCheckoutFile,
} from "../lib/session-move-view";
import type { ComputerMovePayload, ComputerMoveWritersPayload } from "../types";

const STUDIO = COMPUTERS_PRO[1]!;
const DEVBOX = COMPUTERS_PRO[2]!;
const HETZNER = COMPUTERS_PRO[3]!;
const WORKSTATION = COMPUTERS_PRO[4]!;
const GPU_VM = COMPUTERS_PRO[5]!;
const MINI_BUILD = COMPUTERS_PRO[0]!;
const OLD_NUC = COMPUTERS_PRO[6]!;

const BUILD_EU = makeComputerFixture({
  id: "cmp_build_eu",
  name: "build-eu",
  platform: "linux_arm64",
  iconKind: "server",
  status: "connected",
});
const CI_RUNNER = makeComputerFixture({
  id: "cmp_ci_runner",
  name: "ci-runner-02",
  platform: "linux_x86_64",
  iconKind: "server",
  status: "connected",
});
const MAC_MINI = makeComputerFixture({
  id: "cmp_mac_mini",
  name: "mac-mini-lab",
  platform: "darwin_arm64",
  iconKind: "desktop",
  status: "connected",
});
const STAGING_BOX = makeComputerFixture({
  id: "cmp_staging_box",
  name: "staging-box",
  platform: "linux_x86_64",
  iconKind: "server",
  status: "connected",
});

export const MOVE_SESSION_TITLE = "Fix flaky checkout spec";
export const MOVE_PROJECT = "storefront";
export const MOVE_BRANCH = "fix/checkout-flake";
export const MOVE_ORIGIN_URL = "github.com/pedro/storefront";

export const MOVE_MACBOOK: SessionMoveComputer = {
  name: "MacBook",
  platform: LOCAL_COMPUTER.platform,
  iconKind: LOCAL_COMPUTER.iconKind,
};

export const MOVE_DEVBOX_COMPUTER: ComputerFixture = DEVBOX;

function row(
  computer: ComputerFixture,
  projectPath: string | null,
  refusal: string | null = null
): SessionMoveTargetRow {
  return {
    computerId: computer.id,
    name: computer.name,
    platform: computer.platform,
    iconKind: computer.iconKind,
    status: computer.status,
    projectPath,
    refusal,
  };
}

export const MOVE_TARGET_DEVBOX = row(DEVBOX, "/home/pedro/code/storefront");
export const MOVE_TARGET_STUDIO = row(STUDIO, "/Users/pedro/Code/storefront");
export const MOVE_TARGET_BUILD_EU = row(BUILD_EU, "/srv/code/storefront");
export const MOVE_TARGET_CI_RUNNER = row(CI_RUNNER, "/home/ci/storefront");
export const MOVE_TARGET_MAC_MINI = row(MAC_MINI, "/Users/lab/Code/storefront");
export const MOVE_TARGET_STAGING_BOX = row(STAGING_BOX, null);
/** `move_target_unavailable` */
export const MOVE_TARGET_OFFLINE = row(
  WORKSTATION,
  "/home/pedro/storefront",
  "workstation is offline. Last seen 3 hours ago."
);
/** `move_unsupported_version` */
export const MOVE_TARGET_OLD_VERSION = row(
  GPU_VM,
  null,
  "Update gpu-vm to move sessions there. It runs 0.7.9."
);
/** `move_scope_missing`: the link lost the access a move needs. */
export const MOVE_TARGET_UNLINKED = row(
  MINI_BUILD,
  null,
  "This computer can't run sessions on mini-build. Link it again with full access."
);
export const MOVE_TARGET_DISABLED = row(
  OLD_NUC,
  null,
  "old-nuc is turned off in Settings → Computers."
);
export const MOVE_TARGET_CONNECTING = row(
  HETZNER,
  "/srv/storefront",
  "hetzner-eu is still connecting."
);

/** The two computers that can take the session. */
export const MOVE_TARGETS_ELIGIBLE: readonly SessionMoveTargetRow[] = [
  MOVE_TARGET_DEVBOX,
  MOVE_TARGET_STUDIO,
];

/** A 11-computer account: six that can take the session, five unavailable with short reasons. */
export const MOVE_TARGETS_FLEET: readonly SessionMoveTargetRow[] = [
  MOVE_TARGET_DEVBOX,
  MOVE_TARGET_STUDIO,
  MOVE_TARGET_BUILD_EU,
  MOVE_TARGET_CI_RUNNER,
  MOVE_TARGET_MAC_MINI,
  MOVE_TARGET_STAGING_BOX,
  MOVE_TARGET_OFFLINE,
  MOVE_TARGET_OLD_VERSION,
  MOVE_TARGET_UNLINKED,
  MOVE_TARGET_CONNECTING,
  MOVE_TARGET_DISABLED,
];

/** devbox has no copy of the project yet (`move_project_not_found`). */
export const MOVE_TARGETS_PROJECT_MISSING: readonly SessionMoveTargetRow[] = [
  { ...MOVE_TARGET_DEVBOX, projectPath: null },
  MOVE_TARGET_STUDIO,
];

export const MOVE_CAPTURE: SessionMoveCapture = {
  branch: MOVE_BRANCH,
  unpushedCommits: 2,
  changedFiles: 3,
  additions: 31,
  deletions: 2,
  sizeLabel: "4.2 MB",
};

export const MOVE_WRITERS: readonly SessionMoveWriter[] = [
  { id: "dev-server", name: "dev server", command: "npm run dev" },
];

/** Q21: a watcher started after the operator confirmed. */
export const MOVE_WRITERS_CHANGED: readonly SessionMoveWriter[] = [
  ...MOVE_WRITERS,
  { id: "test-watcher", name: "test watcher", command: "npm test -- --watch", isNew: true },
];

export const MOVE_NOTES_DEFAULT: readonly SessionMoveNote[] = [
  { kind: "ignored-not-copied" },
  { kind: "pull-request", label: "PR #412" },
];

/** Q19 and Q20 together: a managed worktree with ignored items, and a branch held on devbox. */
export const MOVE_NOTES_WARNINGS: readonly SessionMoveNote[] = [
  { kind: "ignored-deleted", count: 4, sizeLabel: "312 MB" },
  { kind: "derived-branch", branch: MOVE_BRANCH, derived: `${MOVE_BRANCH}-moved-3f9a` },
  { kind: "pull-request", label: "PR #412" },
];

export const MOVE_NOTES_PROJECT_MISSING: readonly SessionMoveNote[] = [
  { kind: "clone", originUrl: MOVE_ORIGIN_URL, path: "/home/pedro/code/storefront" },
  { kind: "ignored-not-copied" },
];

export const MOVE_NOTES_AFTER_TURN: readonly SessionMoveNote[] = [
  { kind: "after-turn" },
  ...MOVE_NOTES_DEFAULT,
];

/** The target's profiles: the id the move sends and the name the line shows. */
export const MOVE_PROFILES: readonly SessionMoveProfileOption[] = [
  { id: "prof_work", name: "Work" },
  { id: "prof_personal", name: "Personal" },
];

/** The five spec steps (`_uiux.md` S3), identical across progress and failure states. */
export const MOVE_STEPS_COPYING: readonly StepProgressItem[] = [
  {
    id: "stop",
    title: "Stopped processes",
    status: "done",
    detail: "0.4 s",
    caption: "dev server",
  },
  { id: "copy", title: "Copying 2.6 of 4.2 MB", status: "running", detail: "0:06" },
  { id: "prepare", title: "Preparing on devbox", status: "pending" },
  { id: "setup", title: "Running setup on devbox", status: "pending" },
  { id: "start", title: "Starting on devbox", status: "pending" },
];

/** A slow step: the setup on devbox runs long, so it carries its elapsed time. */
export const MOVE_STEPS_PREPARING: readonly StepProgressItem[] = [
  {
    id: "stop",
    title: "Stopped processes",
    status: "done",
    detail: "0.4 s",
    caption: "dev server",
  },
  { id: "copy", title: "Copied 4.2 MB", status: "done", detail: "3.2 s" },
  { id: "prepare", title: "Prepared on devbox", status: "done", detail: "1.1 s" },
  {
    id: "setup",
    title: "Running setup on devbox",
    status: "running",
    detail: "0:42",
    caption: "npm ci · Setup is slow on a fresh worktree.",
  },
  { id: "start", title: "Starting on devbox", status: "pending" },
];

/** `move_branch_race`: the branch moved on devbox while it prepared. Same five spec steps. */
export const MOVE_STEPS_FAILED: readonly StepProgressItem[] = [
  {
    id: "stop",
    title: "Stopped processes",
    status: "done",
    detail: "0.4 s",
    caption: "dev server",
  },
  { id: "copy", title: "Copied 4.2 MB", status: "done", detail: "3.2 s" },
  {
    id: "prepare",
    title: "Preparing on devbox",
    status: "failed",
    caption: `${MOVE_BRANCH} changed on devbox during the move. Try again.`,
    outputLine: `! [rejected] ${MOVE_BRANCH} -> ${MOVE_BRANCH} (non-fast-forward)`,
  },
  { id: "setup", title: "Running setup on devbox", status: "skipped" },
  { id: "start", title: "Starting on devbox", status: "skipped" },
];

/** studio, where the session moved on to from devbox (a chain). */
export const MOVE_STUDIO_COMPUTER: SessionMoveComputer = {
  name: STUDIO.name,
  platform: STUDIO.platform,
  iconKind: STUDIO.iconKind,
};

/** The worktree the MacBook kept because files changed there after the move. */
export const MOVE_RELEASE_PATH = "~/Code/storefront/.worktrees/fix-checkout-flake";
export const MOVE_RELEASE_SIZE = "412 MB";

export const MOVE_RELEASE_FILES: readonly SessionReleaseCheckoutFile[] = [
  { path: "src/cart/apply-coupon.ts" },
  { path: "src/cart/cart-total.test.ts" },
  { path: "e2e/fixtures/coupons.json" },
];

/** The same worktree after an edit landed while the preview was open (`release_preview_stale`). */
export const MOVE_RELEASE_FILES_STALE: readonly SessionReleaseCheckoutFile[] = [
  ...MOVE_RELEASE_FILES,
  { path: "src/cart/coupon-banner.tsx" },
];

/** Q19: ignored items deleted with the worktree; `node_modules` is left out of the count (D-R1-2). */
export const MOVE_RELEASE_IGNORED: readonly string[] = [
  ".env.local",
  "playwright-report/index.html",
  "e2e/.auth/state.json",
  "test-results/last-run.json",
];
export const MOVE_RELEASE_IGNORED_STALE: readonly string[] = [
  ...MOVE_RELEASE_IGNORED,
  "test-results/checkout-retry-1/trace.zip",
];
export const MOVE_RELEASE_REGENERABLE: readonly string[] = ["node_modules", ".turbo"];

/** The branch a fork of the moved copy checks out. */
export const MOVE_FORK_BRANCH = `${MOVE_BRANCH}-fork-3fa1`;

/** Writers as the daemon reports them: a process and an integrated terminal. */
export const MOVE_WRITERS_WITH_TERMINAL: readonly SessionMoveWriter[] = [
  { id: "proc_31a", name: "dev server", command: "npm run dev", kind: "process" },
  { id: "term_2", name: "Terminal 2", command: "npm test -- --watch", kind: "terminal" },
];

/** The same writers as a `computer_move.writers` payload after a watcher started (Q21). */
export const MOVE_WRITERS_PAYLOAD: ComputerMoveWritersPayload = {
  revision: 2,
  confirmed: [{ id: "proc_31a", kind: "process", name: "dev server", command: "npm run dev" }],
  current: [
    { id: "proc_31a", kind: "process", name: "dev server", command: "npm run dev" },
    { id: "term_2", kind: "terminal", name: "Terminal 2", command: "npm test -- --watch" },
  ],
};

/** A managed worktree with four counted ignored items; `node_modules` is left out (D-R1-2). */
export const MOVE_IGNORED_WORKTREE: SessionMoveIgnoredFacts = {
  runsInWorkspaceRoot: false,
  entries: 4,
  sizeLabel: "312 MB",
  partial: false,
  regenerablePresent: ["node_modules"],
};

/** A session in the project root: nothing is deleted on the source, so no warning. */
export const MOVE_IGNORED_WORKSPACE_ROOT: SessionMoveIgnoredFacts = {
  ...MOVE_IGNORED_WORKTREE,
  runsInWorkspaceRoot: true,
};

/** devbox with the preflight facts the dialog reads for it. */
export const MOVE_TARGET_DEVBOX_DEFAULT: SessionMoveTargetRow = {
  ...MOVE_TARGET_DEVBOX,
  defaultProfile: "Work",
};

/** Q20: the branch is checked out in devbox's project root. */
export const MOVE_TARGET_DEVBOX_DERIVED: SessionMoveTargetRow = {
  ...MOVE_TARGET_DEVBOX_DEFAULT,
  derivedBranch: { branch: MOVE_BRANCH, derived: `${MOVE_BRANCH}-moved-3f9a` },
};

/** US-003.EC-5: the session's model is not available on devbox. */
export const MOVE_TARGET_DEVBOX_FALLBACK: SessionMoveTargetRow = {
  ...MOVE_TARGET_DEVBOX_DEFAULT,
  runtimeFallback: { model: "claude-opus-5-5", fallback: "claude-sonnet-5-5" },
};

/** US-008: devbox has no copy of the project and clones the origin. */
export const MOVE_TARGET_DEVBOX_CLONE: SessionMoveTargetRow = {
  ...MOVE_TARGET_DEVBOX_DEFAULT,
  projectPath: null,
  clone: { originUrl: MOVE_ORIGIN_URL, path: "/home/pedro/code/storefront" },
};

/** US-009.EC-2: this session's kept worktree on devbox holds the branch. */
export const MOVE_TARGET_DEVBOX_RELEASE: SessionMoveTargetRow = {
  ...MOVE_TARGET_DEVBOX_DEFAULT,
  releaseHold: { branch: MOVE_BRANCH, files: MOVE_RELEASE_FILES, ignoredCount: 4 },
};

/** Row refusals the dialog shows on unavailable computers (`_dx.md` §Errors). */
export const MOVE_TARGETS_REFUSED: readonly SessionMoveTargetRow[] = [
  MOVE_TARGET_DEVBOX_DEFAULT,
  MOVE_TARGET_OFFLINE,
  MOVE_TARGET_OLD_VERSION,
  MOVE_TARGET_UNLINKED,
  row(
    MAC_MINI,
    "/Users/lab/Code/storefront",
    `mac-mini-lab doesn't run agents. Turn on "Run agents here" there.`
  ),
  row(
    BUILD_EU,
    "/srv/code/storefront",
    "build-eu isn't ready for new work. Try again in a moment."
  ),
  row(
    CI_RUNNER,
    "/home/ci/storefront",
    `${MOVE_BRANCH} differs on ci-runner-02 (9c1e2f0) and here (4ab77d1). Reconcile the branch, then try again.`
  ),
  row(
    STAGING_BOX,
    "/srv/storefront",
    `${MOVE_BRANCH} is checked out at /srv/storefront on staging-box.`
  ),
];

/** `_uiux.md` S3: the source freezes and stops its writers. */
export const MOVE_STEPS_FREEZING: readonly StepProgressItem[] = [
  { id: "stop", title: "Stopping processes", status: "running", caption: "dev server" },
  { id: "copy", title: "Copying changes", status: "pending" },
  { id: "prepare", title: "Preparing on devbox", status: "pending" },
  { id: "setup", title: "Running setup on devbox", status: "pending" },
  { id: "start", title: "Starting on devbox", status: "pending" },
];

/** Prepared, set up and committed: the source waits for devbox to start the session. */
export const MOVE_STEPS_WAITING: readonly StepProgressItem[] = [
  {
    id: "stop",
    title: "Stopped processes",
    status: "done",
    detail: "0.4 s",
    caption: "dev server",
  },
  { id: "copy", title: "Copied 4.2 MB", status: "done", detail: "3.2 s" },
  { id: "prepare", title: "Prepared on devbox", status: "done", detail: "1.1 s" },
  { id: "setup", title: "Ran setup on devbox", status: "done", detail: "48 s" },
  { id: "start", title: "Starting on devbox", status: "running", detail: "0:12" },
];

/** Post-freeze oversize (US-002.EC-1): the changes grew past the limit during the copy. */
export const MOVE_STEPS_OVERSIZE: readonly StepProgressItem[] = [
  {
    id: "stop",
    title: "Stopped processes",
    status: "done",
    detail: "0.4 s",
    caption: "dev server",
  },
  {
    id: "copy",
    title: "Copying changes",
    status: "failed",
    caption: "The changes grew to 612 MB. The limit is 500 MB.",
  },
  { id: "prepare", title: "Preparing on devbox", status: "skipped" },
  { id: "setup", title: "Running setup on devbox", status: "skipped" },
  { id: "start", title: "Starting on devbox", status: "skipped" },
];

export const MOVE_RELEASE_DIGEST = "sha256:4f1c9a0e";
export const MOVE_RELEASE_DIGEST_STALE = "sha256:b27d33c1";

/** The fork dialog's preview of a moved copy: the whole conversation. */
export const MOVE_FORK_PREVIEW: SessionDerivePreviewView = {
  state: "ready",
  headline: "Carries over 6 messages",
  size: "24 KB",
  omitted: null,
  turnInProgress: false,
};

export const MOVE_FORK_COMMITTED_CHILD: SessionDeriveCommittedChildModel = {
  childSessionId: null,
  isOpening: false,
  openError: null,
  open: async () => undefined,
  noteFailure: () => undefined,
};

/** A `computer_move` hop as the session payload carries it; the default is a finished source. */
export function computerMoveFixture(
  overrides: Partial<ComputerMovePayload> = {}
): ComputerMovePayload {
  return {
    move_id: "mv_01JF8Q2Z7K4T",
    role: "source",
    phase: "moved",
    generation: 1,
    source: { computer_id: LOCAL_COMPUTER.id, computer_name: "MacBook", session_id: "sess-9f3a1c" },
    target: { computer_id: DEVBOX.id, computer_name: DEVBOX.name, session_id: "sess-41bd07" },
    worktree: { disposition: "removed" },
    updated_at: "2026-12-08T21:30:14Z",
    ...overrides,
  };
}

export const MOVE_BLOCKING_CHILDREN: readonly MoveChild[] = [
  {
    kind: "side",
    id: "side-pricing",
    parentId: "session-checkout",
    title: "Which pricing rules apply?",
  },
  {
    kind: "subagent",
    id: "child-review",
    subagentId: "sub-review",
    title: "Review checkout changes",
  },
  {
    kind: "session",
    id: "child-tests",
    title: "Run checkout tests",
    unverified: false,
    orphaned: false,
  },
  {
    kind: "session",
    id: "nested-retry",
    title: "Verify the payment callback",
    unverified: true,
    orphaned: false,
  },
];
