/** Snapshots where the number of sessions is the test. */
import type { FleetSession, FleetSnapshot } from "../contract";
import {
  DEVBOX,
  BUILD_FARM,
  CI_RUNNER,
  HETZNER,
  MACBOOK,
  MAC_MINI,
  QA_LINUX,
  STAGING,
  STUDIO,
  WORKSTATION,
  ready,
  session,
} from "./build";
import { volumeMessages, volumeSessions, type VolumeSeed } from "./volume";

const EXTREME_OFFLINE = { ...QA_LINUX, link: "offline", lastSeen: "yesterday" } as const;

const asleepOffline = (sessions: readonly FleetSession[], computerId: string) =>
  sessions.map(item =>
    item.computerId === computerId
      ? { ...item, state: "asleep" as const, question: undefined, answers: undefined }
      : item
  );

/** 124 sessions on six computers. */
const BUSY: readonly VolumeSeed[] = [
  { on: MACBOOK, families: [9, 6, 5], solo: 6 },
  { on: STUDIO, families: [12, 8, 5, 4], solo: 7 },
  { on: DEVBOX, families: [7, 6, 4], solo: 5 },
  { on: MAC_MINI, families: [6, 5], solo: 4 },
  { on: HETZNER, families: [8, 4], solo: 3 },
  { on: STAGING, families: [5], solo: 5 },
];
const BUSY_MESSAGES = { count: 12, busyPairs: 1 };

export function busyScenario(): FleetSnapshot {
  const sessions = volumeSessions(BUSY, { needsYou: 5, failed: 3 });
  return ready(
    BUSY.map(seed => seed.on),
    sessions,
    volumeMessages(sessions, BUSY_MESSAGES)
  );
}

/** 420 sessions on ten computers: 90 on the largest, 1 on the smallest. */
const EXTREME: readonly VolumeSeed[] = [
  { on: MACBOOK, families: [9, 8, 7, 6, 5], solo: 5 },
  { on: STUDIO, families: [18, 14, 11, 9, 8, 7, 6, 5], solo: 12 },
  { on: DEVBOX, families: [15, 12, 9, 8, 7, 6], solo: 7 },
  { on: BUILD_FARM, families: [16, 11, 9, 8, 6, 5], solo: 5 },
  { on: CI_RUNNER, families: [13, 10, 8, 6, 5], solo: 4 },
  { on: HETZNER, families: [14, 9, 7, 6, 5], solo: 3 },
  { on: MAC_MINI, families: [10, 8, 6, 6], solo: 4 },
  { on: STAGING, families: [9, 6, 5], solo: 4 },
  { on: EXTREME_OFFLINE, families: [8, 6, 3], solo: 0 },
  { on: WORKSTATION, families: [], solo: 1 },
];
const EXTREME_MESSAGES = { count: 28, busyPairs: 2 };

export function extremeScenario(): FleetSnapshot {
  const sessions = volumeSessions(EXTREME, { needsYou: 9, failed: 7 });
  const slept = [EXTREME_OFFLINE.id, WORKSTATION.id].reduce(asleepOffline, sessions);
  return ready(
    EXTREME.map(seed => seed.on),
    slept,
    volumeMessages(
      slept.filter(item => item.state !== "asleep"),
      EXTREME_MESSAGES
    )
  );
}

const MANY_NEED_YOU: readonly VolumeSeed[] = [
  { on: MACBOOK, families: [7, 5], solo: 3 },
  { on: STUDIO, families: [8, 4], solo: 2 },
  { on: DEVBOX, families: [6, 4], solo: 3 },
  { on: HETZNER, families: [5], solo: 2 },
  { on: STAGING, families: [4], solo: 1 },
];

export function manyNeedYouScenario(): FleetSnapshot {
  const sessions = volumeSessions(MANY_NEED_YOU, { needsYou: 14, failed: 1 });
  return ready(
    MANY_NEED_YOU.map(seed => seed.on),
    sessions
  );
}

const NO_FAMILIES: readonly VolumeSeed[] = [
  { on: MACBOOK, families: [], solo: 12 },
  { on: STUDIO, families: [], solo: 8 },
  { on: DEVBOX, families: [], solo: 4 },
];

export function noFamiliesScenario(): FleetSnapshot {
  const sessions = volumeSessions(NO_FAMILIES, { needsYou: 2, failed: 1 });
  return ready(
    NO_FAMILIES.map(seed => seed.on),
    sessions
  );
}

const BIG_FAMILY_CHILDREN = 40;
const LOCALES = [
  "Spanish",
  "French",
  "German",
  "Italian",
  "Japanese",
  "Korean",
  "Polish",
  "Turkish",
  "Arabic",
  "Hindi",
  "Dutch",
  "Swedish",
  "Czech",
  "Greek",
  "Finnish",
  "Danish",
  "Hebrew",
  "Thai",
  "Vietnamese",
  "Indonesian",
] as const;
const LOCALE_JOBS = [
  { title: (locale: string) => `Translate to ${locale}`, activity: "Translates the settings page" },
  { title: (locale: string) => `Review ${locale}`, activity: "Checks plurals and dates" },
] as const;
const TRANSLATORS = ["claude", "gemini", "codex", "claude", "opencode"] as const;
const BIG_ASKS = 7;
const BIG_FAILED = 23;
/** The first translations finished. */
const BIG_DONE = 14;

function translationState(index: number): Partial<FleetSession> {
  if (index === BIG_ASKS) {
    return {
      state: "needs_you",
      activity: "Asks for a choice",
      question: "Use the formal or the informal form?",
      answers: ["Formal", "Informal"],
    };
  }
  if (index === BIG_FAILED) return { state: "failed", activity: "The provider did not answer" };
  if (index < BIG_DONE) return { state: "done", activity: "Finished" };
  return index % 6 === 0 ? { state: "waiting", activity: "Waits for the glossary" } : {};
}

/** Four levels: the leader, two parts, their parts and the last workers. */
const DEEP: readonly (readonly [
  id: string,
  parent: string | null,
  title: string,
  activity: string,
])[] = [
  ["deep-0", null, "Rebuild the ledger", "Leads the three parts"],
  ["deep-1", "deep-0", "Write the new store", "Splits the store in two"],
  ["deep-2", "deep-0", "Move the readers", "Moves 3 of 5 readers"],
  ["deep-3", "deep-0", "Check the totals", "Compares both ledgers"],
  ["deep-1a", "deep-1", "Build the write path", "Splits the batches"],
  ["deep-1b", "deep-1", "Build the read path", "Adds the index"],
  ["deep-2a", "deep-2", "Move the reports", "Updates 11 queries"],
  ["deep-1a1", "deep-1a", "Test the batches", "Runs 1,000 batches"],
  ["deep-1a2", "deep-1a", "Measure the lock time", "Records a trace"],
];

export function bigFamilyScenario(): FleetSnapshot {
  const children = Array.from({ length: BIG_FAMILY_CHILDREN }, (_, index) => {
    const job = LOCALE_JOBS[Math.floor(index / LOCALES.length)]!;
    return {
      ...session({
        id: `translate-${index}`,
        on: MACBOOK,
        parent: "translate",
        title: job.title(LOCALES[index % LOCALES.length]!),
        activity: job.activity,
        provider: TRANSLATORS[index % TRANSLATORS.length],
        project: "docs-site",
        age: 118 - index * 2,
      }),
      ...translationState(index),
    };
  });
  const deep = DEEP.map(([id, parent, title, activity], index) =>
    session({
      id,
      on: STUDIO,
      parent: parent ?? undefined,
      title,
      activity,
      provider: index % 3 === 1 ? "codex" : "claude",
      project: "payments-platform",
      age: 150 - index * 9,
    })
  );
  return ready(
    [MACBOOK, STUDIO],
    [
      session({
        id: "translate",
        on: MACBOOK,
        title: "Translate the product",
        activity: `Leads ${BIG_FAMILY_CHILDREN} sessions`,
        project: "docs-site",
        age: 121,
      }),
      ...children,
      ...deep,
    ]
  );
}
