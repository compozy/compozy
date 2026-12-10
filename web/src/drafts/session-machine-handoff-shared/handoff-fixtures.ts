/**
 * Draft-only scene data for the session-machine-handoff screens: the session row, the sidebar
 * (MacBook and devbox sections) and the transcript scenes. Computers, rows and move facts come
 * from `@/systems/session/mocks/session-move-fixtures` and the Remote Computers mocks.
 */
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";
import { REMOTE_SESSION_ENTRIES } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import {
  MOVE_BRANCH,
  MOVE_DEVBOX_COMPUTER,
  MOVE_PROJECT,
  MOVE_SESSION_TITLE,
} from "@/systems/session/mocks/session-move-fixtures";

import type { HandoffTurn } from "./handoff-transcript";

export const HANDOFF_SESSION_ID = "sess-checkout-flake";

export const HANDOFF_SESSION_PAYLOAD: SessionPayload = {
  ...primarySessionFixture,
  id: HANDOFF_SESSION_ID,
  name: MOVE_SESSION_TITLE,
  type: "user",
  state: "active",
  archived_at: null,
  pinned_at: null,
  lineage: undefined,
};

/** "Fix flaky checkout spec" on the MacBook. `state` follows the screen. */
export function handoffSession(
  state: RemoteSessionRowEntry["state"] = "done"
): RemoteSessionRowEntry {
  return {
    id: HANDOFF_SESSION_ID,
    title: MOVE_SESSION_TITLE,
    computerId: "local",
    computerName: "This computer",
    isLocal: true,
    project: MOVE_PROJECT,
    agent: "general",
    model: "Opus 5.5",
    state,
    column: state === "running" ? "in_progress" : "in_review",
    prNumber: 412,
    updatedLabel: "now",
    iconKind: "laptop",
    platform: "darwin_arm64",
    provider: "claude",
    branch: MOVE_BRANCH,
    minutesAgo: 0,
  };
}

/** The same session after it arrived on devbox. */
export function handoffSessionOnDevbox(
  state: RemoteSessionRowEntry["state"] = "running"
): RemoteSessionRowEntry {
  return {
    ...handoffSession(state),
    id: "sess-checkout-flake-devbox",
    computerId: MOVE_DEVBOX_COMPUTER.id,
    computerName: MOVE_DEVBOX_COMPUTER.name,
    isLocal: false,
    iconKind: MOVE_DEVBOX_COMPUTER.iconKind,
    platform: MOVE_DEVBOX_COMPUTER.platform,
  };
}

/** The sidebar: this session first, then the other MacBook and devbox sessions. */
export function handoffSidebar(active: RemoteSessionRowEntry): RemoteSessionRowEntry[] {
  const others = REMOTE_SESSION_ENTRIES.filter(
    entry => entry.computerId === "local" || entry.computerId === MOVE_DEVBOX_COMPUTER.id
  );
  return [active, ...others.filter(entry => entry.id !== active.id)];
}

/** MacBook sessions only — used when no remote computers are linked or Pro is off. */
export function handoffSidebarLocalOnly(active: RemoteSessionRowEntry): RemoteSessionRowEntry[] {
  const others = REMOTE_SESSION_ENTRIES.filter(entry => entry.computerId === "local");
  return [active, ...others.filter(entry => entry.id !== active.id)];
}

const ASK = "The checkout e2e spec fails about one run in five on CI. Find out why and fix it.";

const FIX = [
  "Found it. `applyCoupon` resolved before the cart total was saved, so the spec sometimes read the old total. It now waits for the save, and a unit test covers the race. Two local commits and three uncommitted files are ready.",
  "",
  "The full e2e suite still needs to run. It takes about 20 minutes on this laptop.",
].join("\n");

/** The session on the MacBook before any move: the ask, the fix (3 files, +31 −2), the dev server. */
export const SOURCE_TURNS: readonly HandoffTurn[] = [
  { id: "ask", role: "user", text: ASK },
  {
    id: "fix",
    role: "agent",
    worked: "Worked for 3.8s",
    tools: [
      { id: "read", kind: "read", verb: "Read", object: "e2e/checkout.spec.ts", status: "success" },
      {
        id: "repeat",
        kind: "run",
        verb: "Ran",
        object: "npx playwright test e2e/checkout.spec.ts --repeat-each=20",
        status: "success",
      },
      {
        id: "edit-coupon",
        kind: "edit",
        verb: "Edited",
        object: "src/cart/apply-coupon.ts",
        status: "success",
        additions: 8,
        deletions: 2,
      },
      {
        id: "edit-test",
        kind: "edit",
        verb: "Edited",
        object: "src/cart/apply-coupon.test.ts",
        status: "success",
        additions: 19,
        deletions: 0,
      },
      {
        id: "edit-spec",
        kind: "edit",
        verb: "Edited",
        object: "e2e/checkout.spec.ts",
        status: "success",
        additions: 4,
        deletions: 0,
      },
    ],
    text: FIX,
  },
  { id: "serve", role: "user", text: "Start the dev server so I can check the cart page." },
  {
    id: "served",
    role: "agent",
    tools: [{ id: "dev", kind: "run", verb: "Started", object: "npm run dev", status: "success" }],
    text: "The dev server runs at http://localhost:5173. Open `/cart` to see the fix.",
  },
];

/** The operator asks for the slow suite while the agent still works on the MacBook. */
export const SOURCE_TURNS_WORKING: readonly HandoffTurn[] = [
  ...SOURCE_TURNS,
  { id: "suite", role: "user", text: "Run the full e2e suite and tell me what fails." },
  {
    id: "suite-run",
    role: "agent",
    tools: [
      {
        id: "e2e",
        kind: "run",
        verb: "Running",
        object: "npx playwright test",
        status: "running",
      },
    ],
    text: "Running the full suite now. It takes about 20 minutes here.",
  },
];

/** Six-message MacBook history once the turn settled — shared across move progress, arrival and moved copy. */
export const SOURCE_TURNS_SETTLED: readonly HandoffTurn[] = [
  ...SOURCE_TURNS,
  { id: "suite", role: "user", text: "Run the full e2e suite and tell me what fails." },
  {
    id: "suite-done",
    role: "agent",
    tools: [
      {
        id: "e2e",
        kind: "run",
        verb: "Ran",
        object: "npx playwright test e2e/checkout.spec.ts",
        status: "success",
      },
    ],
    text: "Checkout spec passed on this laptop. The full 180-spec suite is ready to run on devbox.",
  },
];
