/**
 * Pure models for the Swarm Members roster: state grouping, urgency sorting,
 * same-bucket helper nesting, bucket counts (with separate failed/stuck tally),
 * activity-line deduplication, retired reason filtering, and plural formatting.
 */
import {
  memberHeaderBucket,
  type HeaderMemberBucket,
} from "../fixtures/selectors";
import { SWARM_MEMBER_STATE_ORDER, type SwarmMember, type SwarmMemberState } from "../model";

export type RosterGroupKey =
  | "needs_you"
  | "failed"
  | "working"
  | "waiting"
  | "standing_by";

export interface RosterGroupEntry {
  member: SwarmMember;
  helpers: SwarmMember[];
  /** True when a helper was surfaced outside its parent because its state differs from its parent's group. */
  surfacedHelper: boolean;
}

export interface RosterGroup {
  key: RosterGroupKey;
  title: string;
  entries: RosterGroupEntry[];
  /** Total live members in this section, including nested helpers (always matches legend bucket count). */
  totalCount: number;
  /** True when this group mixes distinct states (e.g. "Failed and stuck") so rows keep their own state word. */
  mixedStates: boolean;
}

export interface GridBucketCounts {
  needs_you: number;
  failed: number;
  working: number;
  waiting: number;
  standing_by: number;
  retired: number;
}

export type GridFilterBucket = HeaderMemberBucket | "retired";

const STATE_RANK = new Map<SwarmMemberState, number>(
  SWARM_MEMBER_STATE_ORDER.map((state, index) => [state, index])
);

const GROUP_ORDER: readonly RosterGroupKey[] = [
  "needs_you",
  "failed",
  "working",
  "waiting",
  "standing_by",
];

const REDUNDANT_STATE_PREFIX = /^(waiting on|standing by|needs your|retired\b)/i;

const SHORT_DATE_FORMATTER = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
});

/**
 * Returns what the member is working on without repeating its state word.
 * Falls back to `assignmentTitle` whenever `statusLine` starts with redundant state wording.
 */
export function rosterActivityLine(member: SwarmMember): string {
  if (member.sessionDeleted) return "Session deleted";
  const line = member.statusLine.trim();
  if (!line || REDUNDANT_STATE_PREFIX.test(line)) {
    return member.assignmentTitle;
  }
  return line;
}

/**
 * Shows a retired reason only when it is uncommon ("Session deleted", "Failed",
 * or unmerged work kept). Common retirement text is omitted to keep 82-row lists calm.
 */
export function uncommonRetiredReason(member: SwarmMember): string | null {
  if (member.sessionDeleted) return "Session deleted";
  if (member.retiredReason && /fail|error|crash/i.test(member.retiredReason)) {
    return "Failed";
  }
  if (member.branch?.keptReason) return "Unmerged work";
  return null;
}

/** Expands compact elapsed labels ("41m", "35s", "3h 14m") into plain words for detail labels. */
export function formatElapsedWords(elapsedLabel: string): string {
  return elapsedLabel
    .replace(/(\d+)h\b/g, "$1 hr")
    .replace(/(\d+)m\b/g, "$1 min")
    .replace(/(\d+)s\b/g, "$1 sec");
}

/** Short calendar date ("Dec 3") for read-only earlier swarm bars. */
export function formatShortMonthDay(iso: string): string {
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "";
  return SHORT_DATE_FORMATTER.format(date);
}

export function sortMembersByUrgency(members: readonly SwarmMember[]): SwarmMember[] {
  return [...members].sort((a, b) => {
    const rankDiff = (STATE_RANK.get(a.state) ?? 99) - (STATE_RANK.get(b.state) ?? 99);
    if (rankDiff !== 0) return rankDiff;
    return a.name.localeCompare(b.name);
  });
}

function groupTitleFor(
  key: RosterGroupKey,
  members: readonly SwarmMember[]
): { title: string; mixedStates: boolean } {
  switch (key) {
    case "needs_you":
      return { title: "Needs you", mixedStates: false };
    case "failed": {
      let hasFailed = false;
      let hasStuck = false;
      for (const item of members) {
        if (item.state === "failed") hasFailed = true;
        if (item.state === "stuck") hasStuck = true;
      }
      if (hasFailed && hasStuck) return { title: "Failed and stuck", mixedStates: true };
      if (hasStuck) return { title: "Stuck", mixedStates: false };
      return { title: "Failed", mixedStates: false };
    }
    case "working":
      return { title: "Working", mixedStates: false };
    case "waiting":
      return { title: "Waiting", mixedStates: false };
    case "standing_by":
      return { title: "Standing by", mixedStates: false };
  }
}

/**
 * Groups live non-lead members into urgency-ordered roster sections while nesting
 * helpers under their parent when both share the same state bucket. Helpers in a
 * different state bucket surface into their own state group (`surfacedHelper: true`)
 * so every section count (including nested helpers) matches the legend count exactly.
 */
export function buildRosterGroups(
  members: readonly SwarmMember[],
  bucketFilter: HeaderMemberBucket | null
): RosterGroup[] {
  const liveMembers: SwarmMember[] = [];
  const liveByName = new Map<string, SwarmMember>();

  for (const member of members) {
    if (!member.retired) {
      liveMembers.push(member);
      liveByName.set(member.name, member);
    }
  }

  const helpersByParent = new Map<string, SwarmMember[]>();
  const topLevel: Array<{ member: SwarmMember; surfacedHelper: boolean }> = [];

  for (const member of liveMembers) {
    const parent = member.helperOf ? liveByName.get(member.helperOf) : undefined;
    if (!parent) {
      topLevel.push({ member, surfacedHelper: false });
      continue;
    }

    const parentBucket = memberHeaderBucket(parent);
    const helperBucket = memberHeaderBucket(member);
    if (parentBucket !== helperBucket) {
      topLevel.push({ member, surfacedHelper: true });
      continue;
    }

    const list = helpersByParent.get(parent.name);
    if (list) list.push(member);
    else helpersByParent.set(parent.name, [member]);
  }

  const buckets = new Map<RosterGroupKey, RosterGroupEntry[]>();
  for (const key of GROUP_ORDER) buckets.set(key, []);

  for (const item of topLevel) {
    const bucket = memberHeaderBucket(item.member);
    if (bucketFilter !== null && bucket !== bucketFilter) continue;

    const rawHelpers = helpersByParent.get(item.member.name) ?? [];
    buckets.get(bucket)?.push({
      member: item.member,
      helpers: sortMembersByUrgency(rawHelpers),
      surfacedHelper: item.surfacedHelper,
    });
  }

  const groups: RosterGroup[] = [];
  for (const key of GROUP_ORDER) {
    const entries = buckets.get(key) ?? [];
    if (entries.length === 0) continue;

    entries.sort((a, b) => {
      const rankDiff =
        (STATE_RANK.get(a.member.state) ?? 99) - (STATE_RANK.get(b.member.state) ?? 99);
      if (rankDiff !== 0) return rankDiff;
      return a.member.name.localeCompare(b.member.name);
    });

    const allInGroup: SwarmMember[] = [];
    for (const entry of entries) {
      allInGroup.push(entry.member);
      for (const helper of entry.helpers) allInGroup.push(helper);
    }

    const { title, mixedStates } = groupTitleFor(key, allInGroup);
    groups.push({
      key,
      title,
      entries,
      totalCount: allInGroup.length,
      mixedStates,
    });
  }

  return groups;
}

export function countMembersForGrid(members: readonly SwarmMember[]): GridBucketCounts {
  const counts: GridBucketCounts = {
    needs_you: 0,
    failed: 0,
    working: 0,
    waiting: 0,
    standing_by: 0,
    retired: 0,
  };
  for (const member of members) {
    if (member.retired) {
      counts.retired += 1;
    } else {
      counts[memberHeaderBucket(member)] += 1;
    }
  }
  return counts;
}

/** Splits the destructive bucket into separate `failed` and `stuck` counts for truthful legend labels. */
export function countFailedAndStuck(members: readonly SwarmMember[]): {
  failed: number;
  stuck: number;
} {
  let failed = 0;
  let stuck = 0;
  for (const member of members) {
    if (member.retired) continue;
    if (member.state === "failed") failed += 1;
    else if (member.state === "stuck") stuck += 1;
  }
  return { failed, stuck };
}

export function gridBucketOf(member: SwarmMember): GridFilterBucket {
  return member.retired ? "retired" : memberHeaderBucket(member);
}

export function formatAheadLabel(ahead: number): string {
  if (ahead <= 0) return "Up to date";
  return ahead === 1 ? "1 commit ahead" : `${ahead} commits ahead`;
}

export function formatUncommittedLabel(uncommitted: number): string {
  if (uncommitted <= 0) return "Clean working copy";
  return uncommitted === 1 ? "1 uncommitted file" : `${uncommitted} uncommitted files`;
}

export function formatMemberCount(count: number): string {
  return count === 1 ? "1 member" : `${count} members`;
}

export function formatHelperCount(count: number): string {
  return count === 1 ? "1 helper" : `${count} helpers`;
}
