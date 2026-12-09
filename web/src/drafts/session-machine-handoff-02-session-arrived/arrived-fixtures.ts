/**
 * Scene data for screen 02: "Fix flaky checkout spec" after it arrived on devbox. The earlier
 * conversation is the MacBook transcript from the shared kit; the arrival turn, the move-back
 * targets and the kept worktree files are specific to this screen.
 */
import type { SessionAttachmentItem } from "@/systems/session/lib/session-attachment-items";
import type {
  SessionMoveCapture,
  SessionMoveComputer,
  SessionMoveNote,
  SessionMoveTargetRow,
  SessionReleaseCheckoutFile,
} from "@/systems/session/lib/session-move-view";
import {
  MOVE_BRANCH,
  MOVE_DEVBOX_COMPUTER,
  MOVE_MACBOOK,
  MOVE_NOTES_WARNINGS,
  MOVE_TARGET_DEVBOX,
  MOVE_TARGET_OFFLINE,
  MOVE_TARGET_STUDIO,
} from "@/systems/session/mocks/session-move-fixtures";

import type { HandoffTurn } from "../session-machine-handoff-shared";

export const DEVBOX: SessionMoveComputer = {
  name: MOVE_DEVBOX_COMPUTER.name,
  platform: MOVE_DEVBOX_COMPUTER.platform,
  iconKind: MOVE_DEVBOX_COMPUTER.iconKind,
};

export const DEVBOX_CWD = MOVE_TARGET_DEVBOX.projectPath ?? "/home/pedro/code/storefront";

/** The derived name from screen 01's dialog warning (Q20), so both screens agree. */
const DERIVED_NOTE = MOVE_NOTES_WARNINGS.find(note => note.kind === "derived-branch");
export const DERIVED_BRANCH =
  DERIVED_NOTE?.kind === "derived-branch" ? DERIVED_NOTE.derived : `${MOVE_BRANCH}-moved-3f9a`;

const ARRIVAL_PROMPT = "Continue where you left off on MacBook. Check the moved changes first.";

const CHECK_TEXT = [
  "Everything came along: `fix/checkout-flake` with both commits and the 3 uncommitted files. The `applyCoupon` fix is intact.",
  "",
  "Running the full e2e suite now. devbox has 32 cores, so it should take about 4 minutes instead of 20.",
].join("\n");

/** The first turn on devbox: the default prompt, `git status`, then the full suite. */
export function arrivalTurns(branch: string = MOVE_BRANCH): readonly HandoffTurn[] {
  return [
    { id: "arrival-ask", role: "user", text: ARRIVAL_PROMPT },
    {
      id: "arrival-check",
      role: "agent",
      tools: [
        {
          id: "status",
          kind: "run",
          verb: "Ran",
          object: "git status --short --branch",
          status: "success",
        },
        {
          id: "log",
          kind: "run",
          verb: "Ran",
          object: `git log --oneline origin/main..${branch}`,
          status: "success",
        },
        {
          id: "suite",
          kind: "run",
          verb: "Running",
          object: "npx playwright test --workers=16",
          status: "running",
        },
      ],
      text: CHECK_TEXT,
    },
  ];
}

/** Setup failed on devbox: the agent installs the dependencies itself, then runs the suite. */
export const ARRIVAL_TURNS_SETUP_FAILED: readonly HandoffTurn[] = [
  { id: "arrival-ask", role: "user", text: ARRIVAL_PROMPT },
  {
    id: "arrival-check",
    role: "agent",
    tools: [
      {
        id: "status",
        kind: "run",
        verb: "Ran",
        object: "git status --short --branch",
        status: "success",
      },
      { id: "install", kind: "run", verb: "Running", object: "npm ci", status: "running" },
    ],
    text: "The changes are all here. The project setup failed on devbox, so I'm installing the dependencies before the suite.",
  },
];

/** The move finished; the agent reported the suite. */
export const ARRIVAL_TURNS_DONE: readonly HandoffTurn[] = [
  { id: "arrival-ask", role: "user", text: ARRIVAL_PROMPT },
  {
    id: "arrival-check",
    role: "agent",
    worked: "Worked for 4m 12s",
    tools: [
      {
        id: "status",
        kind: "run",
        verb: "Ran",
        object: "git status --short --branch",
        status: "success",
      },
      {
        id: "suite",
        kind: "run",
        verb: "Ran",
        object: "npx playwright test --workers=16",
        status: "success",
      },
      {
        id: "commit",
        kind: "run",
        verb: "Ran",
        object: 'git commit -am "fix: wait for cart save before coupon"',
        status: "success",
      },
    ],
    text: "All 214 e2e specs pass on devbox, including 20 repeats of the checkout spec. I committed the fix. The branch has 3 unpushed commits.",
  },
];

/** The copied transcript, truncated: the first ask stays, then the newest part (US-004 EC-1). */
export const TRUNCATED_FIRST: readonly HandoffTurn[] = [
  {
    id: "first",
    role: "user",
    text: "Our checkout e2e suite became flaky after the cart refactor. Keep a log of every flaky spec you find this week and fix them one by one.",
  },
];

export const TRUNCATED_COUNT = 1284;

/** The ask that carried two attachments; the screenshot was over the copy budget. */
export const ATTACHMENT_TURN_ID = "ask";

export const ASK_ATTACHMENTS: readonly SessionAttachmentItem[] = [
  {
    kind: "file",
    id: "att-log",
    href: "#",
    filename: "ci-checkout-run-4812.log",
    extension: "LOG",
    sizeLabel: "86 KB",
  },
  {
    kind: "file",
    id: "att-shot",
    href: "#",
    filename: "cart-total-race.png",
    extension: "PNG",
    unavailableLabel: "Not copied · 24 MB",
  },
];

/** The move back seen from devbox: MacBook is this computer. */
export const MOVE_BACK_MACBOOK: SessionMoveTargetRow = {
  computerId: "local",
  name: MOVE_MACBOOK.name,
  platform: MOVE_MACBOOK.platform,
  iconKind: MOVE_MACBOOK.iconKind,
  status: "connected",
  projectPath: "/Users/pedro/Code/storefront",
  refusal: null,
  isThisComputer: true,
};

export const MOVE_BACK_TARGETS: readonly SessionMoveTargetRow[] = [
  MOVE_BACK_MACBOOK,
  MOVE_TARGET_STUDIO,
  MOVE_TARGET_OFFLINE,
];

/** Q14: commits on both sides, so the fast-forward is refused with both commit ids. */
export const MOVE_BACK_TARGETS_DIVERGED: readonly SessionMoveTargetRow[] = [
  {
    ...MOVE_BACK_MACBOOK,
    refusal: `${MOVE_BRANCH} differs on MacBook (a1b2c3d) and devbox (e4f5a6b). Reconcile the branch, then try again.`,
  },
  MOVE_TARGET_STUDIO,
  MOVE_TARGET_OFFLINE,
];

export const MOVE_BACK_CAPTURE: SessionMoveCapture = {
  branch: MOVE_BRANCH,
  unpushedCommits: 3,
  changedFiles: 1,
  additions: 4,
  deletions: 1,
  sizeLabel: "1.8 MB",
};

export const MOVE_BACK_NOTES: readonly SessionMoveNote[] = [
  { kind: "ignored-not-copied" },
  { kind: "pull-request", label: "PR #412" },
];

/** Files the kept worktree on MacBook has and devbox never received (edits after capture). */
export const KEPT_WORKTREE_FILES: readonly SessionReleaseCheckoutFile[] = [
  { path: "e2e/checkout.spec.ts", additions: 6, deletions: 2 },
  { path: "src/cart/cart-total.ts", additions: 3, deletions: 1 },
  { path: "notes/flake-repro.md", additions: 18, deletions: 0 },
];

export const KEPT_WORKTREE_IGNORED = 4;
