/** Snapshots where always-on agents are the test: a team in every situation, and a crowd at rest. */
import type { AlwaysOn, FleetComputer, FleetSession, FleetSnapshot } from "../contract";
import {
  DEVBOX,
  HETZNER,
  MACBOOK,
  STUDIO,
  message,
  ready,
  session,
  type SessionSeed,
} from "./build";
import { volumeSessions, type VolumeSeed } from "./volume";

const DAY_MINUTES = 1_440;

/** Nine agents: three at rest, one of them paused, and six that each do something else. */
const TEAM: readonly SessionSeed[] = [
  {
    id: "maestro",
    on: MACBOOK,
    title: "Maestro",
    activity: "Leads 4 sessions for the winter sale",
    alwaysOn: { nextCheck: "15:00" },
    age: 9 * DAY_MINUTES,
  },
  {
    id: "issue-triage",
    on: MACBOOK,
    title: "Issue triage",
    activity: "Has a proposal",
    state: "needs_you",
    question: "Six new issues describe the same payment error. Start a session to fix it?",
    answers: ["Start", "Not now"],
    alwaysOn: { nextCheck: "14:45" },
    age: 7 * DAY_MINUTES,
  },
  {
    id: "merge-gate",
    on: STUDIO,
    title: "Merge gate",
    activity: "Tells Maestro which pull request goes first",
    provider: "codex",
    alwaysOn: { nextCheck: "14:30" },
    age: 8 * DAY_MINUTES,
  },
  {
    id: "release-watch",
    on: STUDIO,
    title: "Release watch",
    activity: "Reads the release list",
    alwaysOn: { checking: true },
    age: 6 * DAY_MINUTES,
  },
  {
    id: "docs-keeper",
    on: STUDIO,
    title: "Docs keeper",
    activity: "Updates 4 pages about refunds",
    provider: "gemini",
    project: "docs-site",
    alwaysOn: { nextCheck: "18:00" },
    age: 5 * DAY_MINUTES,
  },
  {
    id: "cleaner",
    on: DEVBOX,
    title: "Cleaner",
    activity: "The disk is read-only",
    state: "failed",
    provider: "codex",
    project: "platform-infra",
    alwaysOn: { nextCheck: "15:30" },
    age: 6 * DAY_MINUTES,
  },
  {
    id: "package-watch",
    on: DEVBOX,
    title: "Package watch",
    activity: "Found no new alerts",
    state: "idle",
    project: "platform-infra",
    alwaysOn: { nextCheck: "16:00" },
    age: 5 * DAY_MINUTES,
  },
  {
    id: "test-doctor",
    on: DEVBOX,
    title: "Test doctor",
    activity: "Repaired 2 tests today",
    state: "asleep",
    provider: "gemini",
    project: "platform-infra",
    alwaysOn: { pausedReason: "daily budget reached" },
    age: 4 * DAY_MINUTES,
  },
  {
    id: "cost-watch",
    on: DEVBOX,
    title: "Cost watch",
    activity: "The costs are normal",
    state: "idle",
    project: "platform-infra",
    alwaysOn: { nextCheck: "20:00" },
    age: 3 * DAY_MINUTES,
  },
];

const SALE: readonly SessionSeed[] = [
  {
    id: "sale-banner",
    on: MACBOOK,
    parent: "maestro",
    title: "Sale banner",
    activity: "Checks the banner on small screens",
    age: 74,
  },
  {
    id: "sale-prices",
    on: MACBOOK,
    parent: "maestro",
    title: "Sale prices",
    activity: "Compares 312 prices",
    provider: "codex",
    age: 71,
  },
  {
    id: "sale-emails",
    on: MACBOOK,
    parent: "maestro",
    title: "Sale emails",
    activity: "Waits for the final prices",
    state: "waiting",
    provider: "gemini",
    age: 58,
  },
  {
    id: "sale-tests",
    on: MACBOOK,
    parent: "maestro",
    title: "Sale tests",
    activity: "Runs checkout.spec.ts, 19 of 58",
    age: 33,
  },
];

export function alwaysOnScenario(): FleetSnapshot {
  return ready([MACBOOK, STUDIO, DEVBOX], [...TEAM, ...SALE].map(session), [
    message("maestro", "merge-gate", "message", 11),
    message("merge-gate", "maestro", "answer", 4),
    message("sale-prices", "maestro", "file", 22),
  ]);
}

type AgentRow = readonly [title: string, activity: string, nextCheck: string];

const CROWD: readonly (readonly [on: FleetComputer, agents: readonly AgentRow[]])[] = [
  [
    MACBOOK,
    [
      ["Maestro", "Leads the work on the new cart", "15:00"],
      ["Issue triage", "Sorted 14 issues today", "14:45"],
      ["Inbox helper", "Found no new questions", "15:15"],
      ["Meeting notes", "Sent the notes of the last call", "18:00"],
      ["Review helper", "Reviewed 5 pull requests today", "14:30"],
      ["Design check", "Found no wrong colors", "17:00"],
    ],
  ],
  [
    STUDIO,
    [
      ["Merge gate", "Merged 3 pull requests today", "14:30"],
      ["Release watch", "Reads the release list", "15:00"],
      ["Docs keeper", "The docs are up to date", "18:00"],
      ["Changelog", "Wrote 6 lines today", "19:00"],
      ["Translator", "All texts have a translation", "16:30"],
      ["Link check", "Found no broken links", "20:00"],
      ["Demo keeper", "The demo works", "21:00"],
      ["Price watch", "The prices are the same", "15:45"],
      ["Search watch", "The search is fast", "16:15"],
    ],
  ],
  [
    DEVBOX,
    [
      ["Cleaner", "Removed 48 GB today", "15:30"],
      ["Package watch", "Found no new alerts", "16:00"],
      ["Test doctor", "Asks about a slow test", "17:30"],
      ["Cost watch", "The costs are normal", "20:00"],
      ["Log reader", "Found no new errors", "14:40"],
      ["Speed watch", "The pages are fast", "16:45"],
    ],
  ],
  [
    HETZNER,
    [
      ["Backup watch", "The last copy is good", "22:00"],
      ["Uptime watch", "All pages answer", "14:20"],
      ["Certificate watch", "The next one ends in 41 days", "23:00"],
    ],
  ],
];

/** The four agents of the crowd that do not rest. */
const AWAKE: Readonly<Record<string, Partial<FleetSession>>> = {
  Maestro: { state: "working" },
  "Merge gate": { state: "working", activity: "Asks Maestro about the cart" },
  "Release watch": { state: "working", alwaysOn: { checking: true } },
  "Test doctor": {
    state: "needs_you",
    question: "One test takes 9 minutes. Can I split it?",
    answers: ["Split it", "Keep it"],
  },
};
/** Agents at rest that do not check again until the owner or the next day starts them. */
const PAUSED: Readonly<Record<string, AlwaysOn>> = {
  "Price watch": { pausedReason: "daily budget reached" },
  "Speed watch": { pausedReason: "paused by you" },
};
const CROWD_PROVIDERS = ["claude", "claude", "codex", "claude", "gemini"] as const;
const CROWD_AGE_STEP = 190;

const crowdId = (title: string) => `agent-${title.toLowerCase().replaceAll(" ", "-")}`;

function crowdAgents(): FleetSession[] {
  let count = 0;
  return CROWD.flatMap(([on, rows]) =>
    rows.map(([title, activity, nextCheck]) => {
      count += 1;
      return {
        ...session({
          id: crowdId(title),
          on,
          title,
          activity,
          state: title in PAUSED ? "asleep" : "idle",
          provider: CROWD_PROVIDERS[count % CROWD_PROVIDERS.length],
          project: "platform-infra",
          alwaysOn: PAUSED[title] ?? { nextCheck },
          age: 9 * DAY_MINUTES - count * CROWD_AGE_STEP,
        }),
        ...AWAKE[title],
      };
    })
  );
}

const CROWD_FAMILIES: readonly VolumeSeed[] = [
  { on: MACBOOK, families: [5, 4], solo: 2 },
  { on: STUDIO, families: [6, 3], solo: 1 },
  { on: DEVBOX, families: [4], solo: 2 },
];

/** Twenty-four agents, twenty of them at rest, beside normal families. One place has only homes. */
export function alwaysOnManyScenario(): FleetSnapshot {
  const maestro = crowdId("Maestro");
  const cart = ["Move the cart", "Test the cart"].map((title, index) =>
    session({
      id: `cart-${index}`,
      on: MACBOOK,
      parent: maestro,
      title,
      activity: index === 0 ? "Changes 11 files" : "Runs cart.spec.ts, 7 of 22",
      provider: index === 0 ? "claude" : "codex",
      age: 46 - index * 9,
    })
  );
  return ready(
    CROWD.map(([on]) => on),
    [...crowdAgents(), ...cart, ...volumeSessions(CROWD_FAMILIES, { needsYou: 1, failed: 1 })],
    [
      message(crowdId("Merge gate"), maestro, "message", 8),
      message("cart-1", "cart-0", "message", 17),
    ]
  );
}
