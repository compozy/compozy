/**
 * One real afternoon on one computer: 324 sessions in 12 teams and 24 sessions alone. The counts,
 * the states and the depth come from a real day. The titles are invented.
 */
import type {
  FleetComputer,
  FleetMessage,
  FleetSession,
  FleetSessionState,
  FleetSnapshot,
} from "@/systems/fleet/contract";
import {
  HETZNER,
  MACBOOK,
  message,
  ready,
  session,
  type SessionSeed,
} from "@/systems/fleet/mocks/build";
import { QUESTIONS, SOLO_JOBS, SUBJECTS, TASKS } from "@/systems/fleet/mocks/library";
import { volumeSessions } from "@/systems/fleet/mocks/volume";

export const MAC_STUDIO: FleetComputer = {
  id: "local",
  name: "mac-studio",
  device: "mac-studio",
  model: "Mac Studio",
  link: "online",
  local: true,
};

const DAY = 1_440;

type Mix = readonly (readonly [FleetSessionState, number])[];

interface TeamSeed {
  id: string;
  title: string;
  noun: string;
  project: string;
  state?: FleetSessionState;
  activity: string;
  alwaysOn?: SessionSeed["alwaysOn"];
  provider?: string;
  /** The providers of the children, in turn. */
  crew?: readonly string[];
  /** The sessions below the leader, by state. */
  mix: Mix;
  /** Children by position that lead the next ones, with the size of their own team. */
  leads?: Readonly<Record<number, number>>;
  age: number;
  on?: FleetComputer;
}

const ACTIVITY: Partial<Record<FleetSessionState, string>> = {
  done: "Finished",
  waiting: "Waits for a review",
  idle: "No work now",
  failed: "The provider closed the connection",
};

/** Mixes the states, so a room does not show them in blocks. */
function spread(mix: Mix): readonly FleetSessionState[] {
  const total = mix.reduce((sum, [, count]) => sum + count, 0);
  return mix
    .flatMap(([state, count], row) =>
      Array.from({ length: count }, (_, index) => ({
        state,
        at: ((index + 0.5) / count) * total + row / 100,
      }))
    )
    .sort((a, b) => a.at - b.at)
    .map(({ state }) => state);
}

function team(seed: TeamSeed): readonly FleetSession[] {
  const { id, noun, project, age, mix, leads = {}, crew = ["codex", "codex", "claude"] } = seed;
  const on = seed.on ?? MAC_STUDIO;
  const leader = session({
    id,
    on,
    project,
    age,
    title: seed.title,
    activity: seed.activity,
    state: seed.state,
    provider: seed.provider,
    alwaysOn: seed.alwaysOn,
  });
  let parent = id;
  let seats = 0;
  const below = spread(mix).map((state, index) => {
    const task = TASKS[(index + noun.length) % TASKS.length]!;
    const round = Math.floor(index / TASKS.length);
    const childId = `${id}-${index}`;
    const under = seats > 0 ? parent : id;
    seats = Math.max(0, seats - 1);
    if (leads[index]) [parent, seats] = [childId, leads[index]];
    return session({
      id: childId,
      on,
      parent: under,
      project,
      title: round === 0 ? task.title(noun) : `${task.title(noun)} ${round + 1}`,
      activity: ACTIVITY[state] ?? task.activity,
      provider: crew[index % crew.length],
      state,
      age: Math.max(2, Math.min(age, 600) - 3 - index * 2),
    });
  });
  return [leader, ...below];
}

const BATCH: TeamSeed = {
  id: "batch",
  title: "Checkout batch 12",
  noun: "checkout",
  project: "checkout-web",
  activity: "Plans the next steps",
  mix: [
    ["working", 12],
    ["waiting", 7],
    ["done", 8],
  ],
  leads: { 4: 3, 13: 4 },
  age: 340,
};

const ISSUES: TeamSeed = {
  id: "issues",
  title: "December issues",
  noun: "refund",
  project: "payments-platform",
  activity: "Reads the last review",
  mix: [
    ["working", 6],
    ["waiting", 5],
    ["idle", 1],
  ],
  leads: { 2: 2 },
  age: 210,
};

const MAESTRO: TeamSeed = {
  id: "maestro",
  title: "Maestro",
  noun: "ledger",
  project: "payments-platform",
  state: "waiting",
  activity: "Waits for December issues",
  alwaysOn: { nextCheck: "15:00" },
  mix: [
    ["done", 82],
    ["idle", 1],
    ["failed", 1],
  ],
  leads: { 3: 6, 20: 9, 41: 5, 60: 8 },
  age: 9 * DAY,
};

const SEARCH: TeamSeed = {
  id: "search",
  title: "Rebuild the docs search",
  noun: "search index",
  project: "docs-site",
  state: "waiting",
  activity: "Waits for the index",
  mix: [
    ["working", 1],
    ["done", 9],
  ],
  age: 130,
};

const LEDGER: TeamSeed = {
  id: "ledger",
  title: "Migrate to ledger v2",
  noun: "posting",
  project: "payments-platform",
  state: "waiting",
  activity: "Waits for the migration window",
  mix: [["done", 39]],
  leads: { 6: 4, 18: 5 },
  age: 520,
};

const GATE: TeamSeed = {
  id: "gate",
  title: "Merge gate",
  noun: "merge",
  project: "platform-infra",
  provider: "codex",
  state: "waiting",
  activity: "Waits for the checks",
  alwaysOn: { nextCheck: "14:30" },
  mix: [["done", 4]],
  age: 8 * DAY,
};

const LIVE_TEAMS = [BATCH, ISSUES, MAESTRO, SEARCH, LEDGER, GATE];

/** Six teams that finished, the largest with 55 sessions. */
const QUIET_TEAMS = [55, 43, 6, 5, 5, 4].flatMap((size, index) => {
  const subject = SUBJECTS[index + 8]!;
  const idle = index < 4 ? 1 : 0;
  return team({
    id: `quiet-${index}`,
    title: subject.leader,
    noun: subject.noun,
    project: subject.project,
    state: "done",
    activity: "Finished",
    mix: [
      ["done", size - 1 - idle],
      ["idle", idle],
    ],
    leads: size > 40 ? { 5: 6, 22: 8 } : {},
    age: 700 + index * 260,
  });
});

const ALONE: readonly FleetSessionState[] = [
  "working",
  "waiting",
  "failed",
  "waiting",
  "waiting",
  ...Array.from({ length: 15 }, () => "done" as const),
];

const SOLO = ALONE.map((state, index) => {
  const [title, activity, project] = SOLO_JOBS[index % SOLO_JOBS.length]!;
  return session({
    id: `alone-${index}`,
    on: MAC_STUDIO,
    title,
    activity: ACTIVITY[state] ?? activity,
    project,
    provider: index % 3 === 0 ? "codex" : "claude",
    state,
    age: 24 + index * 31,
  });
});

const RESTING = ["Release watch", "Docs keeper", "Cleaner", "Cost watch"].map((title, index) =>
  session({
    id: `rest-${index}`,
    on: MAC_STUDIO,
    title,
    activity: "At rest",
    state: "idle",
    alwaysOn: { nextCheck: `${16 + index}:00` },
    age: (index + 4) * DAY,
  })
);

const NOW: readonly FleetMessage[] = [
  message("batch", "batch-0", "message", 6),
  message("issues", "issues-1", "answer", 18),
];

const EVERYONE = [...LIVE_TEAMS.flatMap(team), ...QUIET_TEAMS, ...SOLO, ...RESTING];

export const AFTERNOON = ready([MAC_STUDIO], EVERYONE, NOW);

function changed(
  sessions: readonly FleetSession[],
  changes: Readonly<Record<string, Partial<SessionSeed>>>
): readonly FleetSession[] {
  return sessions.map(item => {
    const change = changes[item.id];
    if (!change) return item;
    const asks = change.state === "needs_you";
    const next = session({
      id: item.id,
      on: MAC_STUDIO,
      title: item.title,
      activity: item.activity,
      parent: item.parentId ?? undefined,
      project: item.project,
      provider: item.provider,
      state: item.state,
      age: asks ? 30 : 40,
      ...change,
    });
    return { ...next, startedAt: item.startedAt };
  });
}

/** Two sessions of one team ask, one of another team failed, and a leader asks too. */
export const NEEDS_YOU = ready(
  [MAC_STUDIO],
  changed(EVERYONE, {
    "batch-0": { state: "needs_you", ...QUESTIONS[0] },
    "batch-9": { state: "needs_you", ...QUESTIONS[1] },
    "issues-3": { state: "failed", activity: "The tests did not start" },
    search: { state: "needs_you", ...QUESTIONS[3] },
  }),
  NOW
);

export const CALM = ready(
  [MAC_STUDIO],
  [...team(SEARCH), ...QUIET_TEAMS, ...SOLO.filter(item => item.state === "done"), ...RESTING]
);

/** The issues team finished some minutes ago. It keeps its place before it leaves the floor. */
export const JUST_FINISHED = ready(
  [MAC_STUDIO],
  EVERYONE.map(item =>
    item.id === "issues" || item.id.startsWith("issues-")
      ? { ...item, state: "done" as const, activity: "Finished 3 minutes ago", recent: true }
      : item
  )
);

/** The same team later. It is in the room of the finished work. */
export const FINISHED_LATER = ready(
  [MAC_STUDIO],
  JUST_FINISHED.sessions.map(item =>
    item.recent ? { ...item, activity: "Finished", recent: undefined } : item
  )
);

/** Thirty-two teams that work at the same time. */
export const MANY_TEAMS = ready(
  [MAC_STUDIO],
  [
    ...volumeSessions(
      [
        {
          on: MAC_STUDIO,
          families: Array.from({ length: 32 }, (_, index) => 4 + ((index * 7) % 26)),
          solo: 10,
        },
      ],
      { needsYou: 3, failed: 3 }
    ),
    ...RESTING,
  ]
);

/** Sessions on the cloud server that the large team on the Mac Studio started. */
const FAR_CREW = team({
  ...BATCH,
  id: "batch-far",
  noun: "load",
  on: HETZNER,
  leads: {},
  mix: [
    ["working", 9],
    ["waiting", 2],
    ["done", 4],
  ],
}).slice(1);

export const COMPUTERS: FleetSnapshot = ready(
  [MAC_STUDIO, { ...MACBOOK, id: "macbook", local: false }, HETZNER],
  [
    ...EVERYONE,
    ...volumeSessions([{ on: { ...MACBOOK, id: "macbook" }, families: [9, 5], solo: 3 }], {
      needsYou: 1,
      failed: 0,
    }),
    ...volumeSessions([{ on: HETZNER, families: [18, 7, 4], solo: 2 }], { needsYou: 0, failed: 1 }),
    ...FAR_CREW.map(item => ({ ...item, parentId: BATCH.id })),
  ],
  NOW
);

/** The child of the large team that leads its own sessions. */
export const NESTED_TEAM = "batch-4";
