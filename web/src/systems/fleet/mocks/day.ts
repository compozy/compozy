/**
 * The normal day: four computers, five families, sixteen sessions, one question for the owner, and
 * three always-on agents. One of them leads a session.
 */
import type { FleetMessage, FleetSession, FleetSnapshot } from "../contract";
import { DEVBOX, MACBOOK, STUDIO, WORKSTATION, message, ready, session } from "./build";

/** The session that asks a question in `day`, for the state with its panel open. */
export const DAY_NEEDS_YOU_ID = "fix-form";
/** The leader of the family that `family-focus` lights. */
export const DAY_FOCUS_LEADER_ID = "ship-checkout";

export const MACBOOK_DAY: readonly FleetSession[] = [
  session({
    id: "ship-checkout",
    on: MACBOOK,
    title: "Ship checkout",
    activity: "Merges the form and the cart",
    age: 96,
  }),
  session({
    id: "fix-form",
    on: MACBOOK,
    parent: "ship-checkout",
    title: "Fix the form",
    activity: "Asks to install a package",
    state: "needs_you",
    question: "Can I install react-hook-form 7.62?",
    age: 88,
  }),
  session({
    id: "write-tests",
    on: MACBOOK,
    parent: "ship-checkout",
    title: "Write tests",
    activity: "Runs checkout.spec.ts, 41 of 58",
    provider: "gemini",
    age: 84,
  }),
  session({
    id: "review-cart",
    on: MACBOOK,
    parent: "ship-checkout",
    title: "Review cart",
    activity: "Reads cart-summary.tsx",
    provider: "codex",
    age: 41,
  }),
  session({
    id: "mobile-app",
    on: MACBOOK,
    title: "Mobile app",
    activity: "Waits for the two builds",
    state: "waiting",
    provider: "codex",
    project: "launch-hq",
    age: 72,
  }),
  session({
    id: "iphone-build",
    on: MACBOOK,
    parent: "mobile-app",
    title: "iPhone build",
    activity: "Archives build 214",
    provider: "codex",
    project: "launch-hq",
    age: 66,
  }),
  session({
    id: "android-build",
    on: MACBOOK,
    parent: "mobile-app",
    title: "Android build",
    activity: "Build 214 is in internal testing",
    state: "done",
    project: "launch-hq",
    age: 64,
  }),
];

const REMOTE_DAY: readonly FleetSession[] = [
  session({
    id: "fix-refunds",
    on: STUDIO,
    title: "Fix refunds",
    activity: "Compares the ledger with the bank file",
    project: "payments-platform",
    age: 133,
  }),
  session({
    id: "move-payments",
    on: STUDIO,
    parent: "fix-refunds",
    title: "Move payments",
    activity: "Copies rows to payouts_v2, 62%",
    project: "payments-platform",
    age: 120,
  }),
  session({
    id: "check-bank-file",
    on: STUDIO,
    parent: "fix-refunds",
    title: "Check bank file",
    activity: "Parses the December settlement",
    provider: "codex",
    project: "payments-platform",
    age: 118,
  }),
  session({
    id: "watch-logs",
    on: STUDIO,
    parent: "fix-refunds",
    title: "Watch logs",
    activity: "No refund errors in 14 minutes",
    state: "waiting",
    provider: "gemini",
    project: "payments-platform",
    age: 52,
  }),
  session({
    id: "nightly-checks",
    on: DEVBOX,
    parent: "mobile-app",
    title: "Nightly checks",
    activity: "Reads the results of the slow tests",
    provider: "codex",
    project: "platform-infra",
    age: 38,
  }),
  session({
    id: "slow-tests",
    on: DEVBOX,
    parent: "nightly-checks",
    title: "Slow tests",
    activity: "Runs the full suite, 212 of 340",
    project: "platform-infra",
    age: 34,
  }),
  session({
    id: "scan-packages",
    on: DEVBOX,
    parent: "nightly-checks",
    title: "Scan packages",
    activity: "Checks 1,204 packages for alerts",
    provider: "opencode",
    project: "platform-infra",
    age: 33,
  }),
  session({
    id: "docs-site",
    on: WORKSTATION,
    title: "Docs site",
    activity: "Rebuilt the receipts pages",
    state: "asleep",
    provider: "gemini",
    project: "docs-site",
    age: 260,
  }),
  session({
    id: "broken-links",
    on: WORKSTATION,
    parent: "docs-site",
    title: "Broken links",
    activity: "Found 7 broken links",
    state: "asleep",
    provider: "codex",
    project: "docs-site",
    age: 242,
  }),
];

/** The agents of the day. One leads a session, one rests and one checks. */
const DAY_AGENTS: readonly FleetSession[] = [
  session({
    id: "maestro",
    on: STUDIO,
    title: "Maestro",
    activity: "Leads the search upgrade",
    project: "platform-infra",
    alwaysOn: { nextCheck: "15:00" },
    age: 4_320,
  }),
  session({
    id: "upgrade-search",
    on: STUDIO,
    parent: "maestro",
    title: "Upgrade search",
    activity: "Rebuilds the index, 38%",
    provider: "codex",
    project: "platform-infra",
    age: 27,
  }),
  session({
    id: "merge-gate",
    on: DEVBOX,
    title: "Merge gate",
    activity: "Merged 3 pull requests today",
    state: "idle",
    provider: "codex",
    project: "platform-infra",
    alwaysOn: { nextCheck: "14:30" },
    age: 5_760,
  }),
  session({
    id: "release-watch",
    on: MACBOOK,
    title: "Release watch",
    activity: "Reads the release list",
    project: "platform-infra",
    alwaysOn: { checking: true },
    age: 2_880,
  }),
];

const DAY_MESSAGES: readonly FleetMessage[] = [
  message("fix-refunds", "ship-checkout", "file", 9),
  message("mobile-app", "nightly-checks", "started", 27),
  message("fix-form", "ship-checkout", "message", 14),
];

export function dayScenario(): FleetSnapshot {
  return ready(
    [MACBOOK, STUDIO, DEVBOX, WORKSTATION],
    [...MACBOOK_DAY, ...REMOTE_DAY, ...DAY_AGENTS],
    DAY_MESSAGES
  );
}

const TRAFFIC_PAIRS: readonly (readonly [string, string])[] = [
  ["ship-checkout", "fix-refunds"],
  ["fix-refunds", "ship-checkout"],
  ["write-tests", "check-bank-file"],
  ["move-payments", "review-cart"],
  ["ship-checkout", "move-payments"],
  ["mobile-app", "nightly-checks"],
  ["nightly-checks", "mobile-app"],
  ["slow-tests", "iphone-build"],
];
const TRAFFIC_KINDS: readonly FleetMessage["kind"][] = ["message", "answer", "message", "file"];
const SLOW_PAIR: readonly (readonly [string, string, FleetMessage["kind"], number])[] = [
  ["watch-logs", "slow-tests", "message", 6],
  ["scan-packages", "fix-refunds", "file", 21],
  ["fix-refunds", "nightly-checks", "answer", 44],
];
const MESSAGES_IN_A_MINUTE = 40;
const SECONDS = 60;

/** Forty messages in one minute: two busy pairs of places and one quiet pair. */
export function manyMessagesScenario(): FleetSnapshot {
  const busy = Array.from({ length: MESSAGES_IN_A_MINUTE - SLOW_PAIR.length }, (_, index) => {
    const [from, to] = TRAFFIC_PAIRS[index % TRAFFIC_PAIRS.length]!;
    const age = 1 + Math.floor((index * (SECONDS - 1)) / MESSAGES_IN_A_MINUTE);
    return message(from, to, TRAFFIC_KINDS[index % TRAFFIC_KINDS.length]!, age);
  });
  const quiet = SLOW_PAIR.map(([from, to, kind, age]) => message(from, to, kind, age));
  return { ...dayScenario(), messages: [...busy, ...quiet] };
}
