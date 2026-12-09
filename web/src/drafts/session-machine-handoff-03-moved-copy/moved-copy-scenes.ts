/**
 * Scene data for the read-only copy on the MacBook after the move: the sidebar in each state,
 * the archived shelf, the forked session and the fork dialog preview.
 */
import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import { REMOTE_SESSION_ENTRIES } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import type { SessionDeriveCommittedChildModel } from "@/systems/session/hooks/use-session-derive-committed-child";
import type { SessionDerivePreviewView } from "@/systems/session/lib/session-derive-view";
import {
  MOVE_DEVBOX_COMPUTER,
  MOVE_FORK_BRANCH,
  MOVE_SESSION_TITLE,
  MOVE_TARGET_STUDIO,
} from "@/systems/session/mocks/session-move-fixtures";

import type { HandoffTurn } from "../session-machine-handoff-shared/handoff-transcript";
import {
  handoffSession,
  handoffSessionOnDevbox,
} from "../session-machine-handoff-shared/handoff-fixtures";

const DEVBOX_ID = MOVE_DEVBOX_COMPUTER.id;

/** The moved copy on the MacBook: archived, it points to devbox. */
export const MOVED_COPY: RemoteSessionRowEntry = {
  ...handoffSession("idle"),
  column: "done",
  updatedLabel: "12m",
  minutesAgo: 12,
  movedTo: "devbox",
};

/** The session where it runs now, on devbox. */
const ON_DEVBOX = handoffSessionOnDevbox("running");

/** The same session after it moved on to studio (a chain). */
const ON_STUDIO: RemoteSessionRowEntry = {
  ...ON_DEVBOX,
  id: "sess-checkout-flake-studio",
  computerId: MOVE_TARGET_STUDIO.computerId,
  computerName: MOVE_TARGET_STUDIO.name,
  iconKind: MOVE_TARGET_STUDIO.iconKind,
  platform: MOVE_TARGET_STUDIO.platform,
};

const OTHERS = REMOTE_SESSION_ENTRIES.filter(
  entry => entry.computerId === "local" || entry.computerId === DEVBOX_ID
);

export type MovedSidebar = "reachable" | "offline" | "unlinked" | "chain";

/**
 * The active list from the MacBook. The moved copy is not in it: it lives on the archived shelf.
 * The session shows where it runs now.
 */
export function movedSidebar(kind: MovedSidebar): RemoteSessionRowEntry[] {
  const local = OTHERS.filter(entry => entry.computerId === "local");
  const devbox = OTHERS.filter(entry => entry.computerId === DEVBOX_ID);
  switch (kind) {
    case "reachable":
      return [ON_DEVBOX, ...local, ...devbox];
    case "offline":
      return [
        ...local,
        ...[ON_DEVBOX, ...devbox].map(entry => ({ ...entry, computerOffline: true })),
      ];
    case "unlinked":
      return local;
    case "chain":
      return [ON_STUDIO, ...local, ...devbox];
  }
}

function archived(
  id: string,
  title: string,
  minutesAgo: number,
  updatedLabel: string
): RemoteSessionRowEntry {
  return {
    ...handoffSession("idle"),
    id,
    title,
    column: "done",
    prNumber: undefined,
    branch: undefined,
    updatedLabel,
    minutesAgo,
  };
}

/** The archived shelf: the moved copy first, then older archived sessions. */
export const ARCHIVED_SHELF: readonly RemoteSessionRowEntry[] = [
  MOVED_COPY,
  archived("sess-arch-1", "Bump Playwright to 1.58", 180, "3h"),
  archived("sess-arch-2", "Remove the legacy coupon endpoint", 1440, "1d"),
  archived("sess-arch-3", "Split checkout e2e into shards", 4320, "3d"),
];

/** The fork of the moved copy, on the MacBook. */
export const FORKED: RemoteSessionRowEntry = {
  ...handoffSession("running"),
  id: "sess-checkout-flake-fork",
  title: `${MOVE_SESSION_TITLE} (fork)`,
  branch: MOVE_FORK_BRANCH,
  prNumber: undefined,
};

export function forkedSidebar(): RemoteSessionRowEntry[] {
  return [FORKED, ON_DEVBOX, ...OTHERS];
}

/** The fork's own first turns, after the fork divider. */
export const FORK_TURNS: readonly HandoffTurn[] = [
  {
    id: "fork-ask",
    role: "user",
    text: "devbox runs the full suite. Here, try a retry in the spec instead of the wait, so we can compare.",
  },
  {
    id: "fork-check",
    role: "agent",
    tools: [
      { id: "status", kind: "run", verb: "Ran", object: "git status --short", status: "success" },
      {
        id: "retry",
        kind: "edit",
        verb: "Editing",
        object: "e2e/checkout.spec.ts",
        status: "running",
      },
    ],
    text: `I am on \`${MOVE_FORK_BRANCH}\` with the three changed files from the move. I am adding a retry around the total check now.`,
  },
];

/** What the fork carries: the whole conversation of the moved copy. */
export const FORK_PREVIEW: SessionDerivePreviewView = {
  state: "ready",
  headline: "Carries over 6 messages",
  size: "24 KB",
  omitted: null,
  turnInProgress: false,
};

export const FORK_COMMITTED_CHILD: SessionDeriveCommittedChildModel = {
  childSessionId: null,
  isOpening: false,
  openError: null,
  open: async () => undefined,
  noteFailure: () => undefined,
};
