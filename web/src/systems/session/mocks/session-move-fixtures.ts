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

import type { SessionReleaseCheckoutFile } from "../components/session-release-checkout-dialog-view";
import type {
  SessionMoveCapture,
  SessionMoveComputer,
  SessionMoveNote,
  SessionMoveTargetRow,
  SessionMoveWriter,
} from "../lib/session-move-view";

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

export const MOVE_PROFILES = ["Work", "Personal"] as const;

/** The five spec steps (`_uiux.md` S3), identical across progress and failure states. */
export const MOVE_STEPS_COPYING: readonly StepProgressItem[] = [
  { id: "stop", title: "Stopped processes", status: "done", detail: "0.4 s", caption: "dev server" },
  { id: "copy", title: "Copying 2.6 of 4.2 MB", status: "running", detail: "0:06" },
  { id: "prepare", title: "Preparing on devbox", status: "pending" },
  { id: "setup", title: "Running setup on devbox", status: "pending" },
  { id: "start", title: "Starting on devbox", status: "pending" },
];

/** A slow step: the setup on devbox runs long, so it carries its elapsed time. */
export const MOVE_STEPS_PREPARING: readonly StepProgressItem[] = [
  { id: "stop", title: "Stopped processes", status: "done", detail: "0.4 s", caption: "dev server" },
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
  { id: "stop", title: "Stopped processes", status: "done", detail: "0.4 s", caption: "dev server" },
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
  { path: "src/cart/apply-coupon.ts", additions: 3, deletions: 1 },
  { path: "src/cart/cart-total.test.ts", additions: 14, deletions: 0 },
  { path: "e2e/fixtures/coupons.json", additions: 6, deletions: 2 },
];

/** The same worktree after an edit landed while the preview was open (`release_preview_stale`). */
export const MOVE_RELEASE_FILES_STALE: readonly SessionReleaseCheckoutFile[] = [
  ...MOVE_RELEASE_FILES,
  { path: "src/cart/coupon-banner.tsx", additions: 22, deletions: 4 },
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
