/** Generated volume. A seeded sequence gives the same snapshot for each load. */
import type { FleetComputer, FleetMessage, FleetSession, FleetSessionState } from "../contract";
import { interactionOf, message, session } from "./build";
import { FAILURES, QUESTIONS, SOLO_JOBS, SUBJECTS, TASKS } from "./library";

export interface VolumeSeed {
  on: FleetComputer;
  /** Sessions in each family, the leader included. */
  families: readonly number[];
  solo: number;
}

export interface VolumeCounts {
  needsYou: number;
  failed: number;
}

/** Every this many children, one child leads two or three sessions of its own. */
const SUB_LEADER_EVERY = 9;
const SUB_FAMILY_SIZE = 2;
const PROVIDERS = ["claude", "claude", "codex", "claude", "gemini", "codex", "cursor"] as const;
const CALM: readonly FleetSessionState[] = [
  "working",
  "done",
  "working",
  "waiting",
  "working",
  "done",
  "working",
  "idle",
  "done",
  "working",
];
const FAMILY_AGE_STEP = 17;
const SOLO_AGE_STEP = 11;

function pick<T>(list: readonly T[], index: number): T {
  return list[index % list.length]!;
}

interface Cursor {
  subject: number;
  solo: number;
  provider: number;
  state: number;
}

function familySessions(on: FleetComputer, size: number, cursor: Cursor): FleetSession[] {
  const subject = pick(SUBJECTS, cursor.subject);
  const id = `${on.id}-f${cursor.subject}`;
  const age = 40 + (cursor.subject % 12) * FAMILY_AGE_STEP;
  const taskShift = cursor.subject * 5;
  cursor.subject += 1;
  const leader = session({
    id,
    on,
    title: subject.leader,
    activity: `Leads ${size - 1} sessions`,
    provider: pick(PROVIDERS, cursor.provider++),
    project: subject.project,
    age,
  });
  const children: FleetSession[] = [];
  let subLeader: string | null = null;
  let subSeats = 0;
  for (let index = 0; index < size - 1; index += 1) {
    const task = pick(TASKS, taskShift + index);
    const childId = `${id}-${index}`;
    const parent: string = subLeader !== null && subSeats > 0 ? subLeader : id;
    if (parent !== id) subSeats -= 1;
    const leads = index % SUB_LEADER_EVERY === SUB_LEADER_EVERY - 1 && index + 2 < size - 1;
    if (leads) [subLeader, subSeats] = [childId, SUB_FAMILY_SIZE];
    children.push(
      session({
        id: childId,
        on,
        parent: leads ? id : parent,
        title: task.title(subject.noun),
        activity: task.activity,
        provider: pick(PROVIDERS, cursor.provider++),
        project: subject.project,
        state: leads ? "working" : pick(CALM, cursor.state++),
        age: age - 1 - (index * (age - 2)) / size,
      })
    );
  }
  return [leader, ...children];
}

function soloSession(on: FleetComputer, cursor: Cursor): FleetSession {
  const [title, activity, project] = pick(SOLO_JOBS, cursor.solo);
  const index = cursor.solo;
  cursor.solo += 1;
  return session({
    id: `${on.id}-s${index}`,
    on,
    title,
    activity,
    project,
    provider: pick(PROVIDERS, cursor.provider++),
    state: pick(CALM, cursor.state++),
    age: 6 + (index % 23) * SOLO_AGE_STEP,
  });
}

/** Spreads questions and failures over the whole list, away from leaders. */
function spread(sessions: readonly FleetSession[], counts: VolumeCounts): FleetSession[] {
  const leaders = new Set(sessions.map(item => item.parentId));
  const open = sessions.flatMap(item => (leaders.has(item.id) ? [] : [item.id]));
  const marks = new Map<string, "needs_you" | "failed">();
  const total = counts.needsYou + counts.failed;
  for (let index = 0; index < total; index += 1) {
    const id = open[Math.floor(((index + 0.5) * open.length) / total)]!;
    const failed =
      Math.floor(((index + 1) * counts.failed) / total) >
      Math.floor((index * counts.failed) / total);
    marks.set(id, failed ? "failed" : "needs_you");
  }
  let asked = 0;
  let broke = 0;
  return sessions.map(item => {
    const mark = marks.get(item.id);
    if (mark === "needs_you") {
      const { choices, ...ask } = pick(QUESTIONS, asked++);
      return { ...item, state: mark, ...ask, interaction: interactionOf(item, choices) };
    }
    if (mark === "failed") return { ...item, state: mark, activity: pick(FAILURES, broke++) };
    if (item.state === "done") return { ...item, activity: "Finished" };
    return item;
  });
}

export function volumeSessions(
  seeds: readonly VolumeSeed[],
  counts: VolumeCounts
): readonly FleetSession[] {
  const cursor: Cursor = { subject: 0, solo: 0, provider: 0, state: 0 };
  const sessions = seeds.flatMap(seed => [
    ...seed.families.flatMap(size => familySessions(seed.on, size, cursor)),
    ...Array.from({ length: seed.solo }, () => soloSession(seed.on, cursor)),
  ]);
  return spread(sessions, counts);
}

const KINDS: readonly FleetMessage["kind"][] = ["message", "file", "answer"];
const AGE_STEP = 7;
const WINDOW = 60;
/** One message in this many goes to a quiet pair. */
const QUIET_EVERY = 4;

export interface TrafficSeed {
  count: number;
  /** Pairs of neighboring computers that carry most of the messages. */
  busyPairs: number;
}

/** Traffic between the first leaders of neighboring computers. */
export function volumeMessages(
  sessions: readonly FleetSession[],
  traffic: TrafficSeed
): readonly FleetMessage[] {
  const first = new Map<string, FleetSession>();
  for (const item of sessions) {
    if (item.parentId === null && !first.has(item.computerId)) first.set(item.computerId, item);
  }
  const ends = [...first.values()];
  return Array.from({ length: traffic.count }, (_, index) => {
    const quiet = index % QUIET_EVERY === QUIET_EVERY - 1;
    const turn = Math.floor(index / QUIET_EVERY);
    const start = quiet ? traffic.busyPairs + turn : (index - turn) % traffic.busyPairs;
    const from = pick(ends, start);
    const to = pick(ends, start + 1);
    return message(from.id, to.id, pick(KINDS, index), 2 + ((index * AGE_STEP) % (WINDOW - 2)));
  });
}
