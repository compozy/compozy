/** Members, groups and the items that need the operator, from the lists of the tree. */
import type { PanelBlock, PanelItem, PanelNode, PanelRow } from "../../types";
import { LEAD_GROUP_ID } from "./identity";
import type {
  TeamAttention,
  TeamAttentionCode,
  TeamGroup,
  TeamMember,
  TeamOverview,
} from "./types";
import {
  blockOf,
  blocksOf,
  causeOf,
  groupKindOf,
  LIST_BLOCKS,
  partRef,
  timeOf,
  workStateOf,
  type WireContext,
} from "./wire";

export interface WireTeam {
  groups: readonly TeamGroup[];
  /** The lead comes first. */
  members: readonly TeamMember[];
}

function memberOfRow(row: PanelRow, groupId: string | undefined, context: WireContext): TeamMember {
  const lead = groupId === LEAD_GROUP_ID || row.id === LEAD_GROUP_ID;
  const state = workStateOf(row.status);
  const since = timeOf(row.since);
  return {
    name: row.id,
    role: lead ? "lead" : "member",
    groupId: lead ? undefined : groupId || undefined,
    parent: row.parent || undefined,
    state,
    stateText: state === "unknown" ? row.secondary_state || undefined : undefined,
    task: row.subtitle ?? "",
    headline: row.headline || undefined,
    since,
    leftAt: row.code === "left" ? since : undefined,
    waitingFor: row.waiting_for?.[0],
    cause: causeOf(row.cause),
    sessionId: row.session_id || undefined,
    model: row.model || undefined,
    tokens: row.tokens ?? undefined,
    part: partRef(row.part, context),
    actions: row.actions ?? [],
  };
}

/**
 * One list block has a limited number of rows, so a team can fill more than one. The row of a member
 * part has the role `member`.
 */
export function wireTeam(
  blocks: readonly PanelBlock[] | undefined,
  context: WireContext,
  role = "team"
): WireTeam | undefined {
  const lists = blocksOf(blocks, role, LIST_BLOCKS);
  if (lists.length === 0) return undefined;
  const groups = new Map<string, TeamGroup>();
  const members = new Map<string, TeamMember>();
  for (const group of lists.flatMap(block => block.groups ?? [])) {
    // The program can put the helpers of a member in the row of that member.
    for (const row of group.rows.flatMap(entry => [entry, ...(entry.children ?? [])])) {
      const groupId = group.id || row.group;
      const member = memberOfRow(row, groupId, context);
      members.set(member.name, member);
      // A group without a task does not show.
      if (member.groupId && !groups.has(member.groupId)) {
        groups.set(member.groupId, {
          id: member.groupId,
          // A list that groups by another fact gives no ID, so its title is not the group.
          title: (group.id && group.title) || member.groupId,
          kind: group.id ? groupKindOf(group.kind) : undefined,
        });
      }
    }
  }
  const ordered = [...members.values()];
  return {
    groups: [...groups.values()],
    members: [
      ...ordered.filter(member => member.role === "lead"),
      ...ordered.filter(member => member.role === "member"),
    ],
  };
}

/** A lane has a status only when its member left. Without a report, its task is closed. */
function laneState(status: string | undefined): TeamMember["state"] {
  return status === "left" ? "closed" : workStateOf(status);
}

function membersOfLanes(lanes: readonly PanelNode[]): readonly TeamMember[] {
  return lanes.map(lane => {
    const lead = lane.id === LEAD_GROUP_ID || lane.group === LEAD_GROUP_ID;
    return {
      name: lane.id,
      role: lead ? "lead" : "member",
      groupId: lead ? undefined : lane.group || undefined,
      state: laneState(lane.status),
      task: lane.subtitle ?? "",
      sessionId: lane.session_id || undefined,
      actions: [],
    };
  });
}

/**
 * The roster with the members that only Activity has. That tab sends no roster: its lanes name the
 * members, and its token rows have the reference that opens a member.
 */
export function withActivityMembers(
  roster: readonly TeamMember[],
  blocks: readonly PanelBlock[] | undefined,
  context: WireContext
): readonly TeamMember[] {
  const members = new Map(roster.map(member => [member.name, member]));
  for (const member of membersOfLanes(blockOf(blocks, "entries", "timeline")?.lanes ?? [])) {
    if (!members.has(member.name)) members.set(member.name, member);
  }
  for (const row of (blockOf(blocks, "tokens", "list")?.groups ?? []).flatMap(({ rows }) => rows)) {
    const known = members.get(row.title);
    if (known?.part) continue;
    // The row describes the use of one model, so only its identity and its state are of the member.
    const { title, status, session_id, part } = row;
    const member =
      known ?? memberOfRow({ id: title, title, status, session_id }, row.group, context);
    members.set(title, { ...member, part: partRef(part, context) });
  }
  return [...members.values()];
}

const ATTENTION_CODES: ReadonlySet<string> = new Set<TeamAttentionCode>([
  "question",
  "member_stopped",
  "lead_archived",
  "lead_unavailable",
  "limit",
  "closing",
  "undelivered",
  "wait_cycle",
  "quiet",
  "other",
]);

/** The program gives the answer as a composer, because the host accepts fields only from one. */
function answerOf(row: PanelRow): TeamAttention["answer"] {
  const composer = row.detail?.find(block => block.type === "composer");
  const { action, field } = composer?.submit ?? {};
  return action && field ? { action, field, mention: composer?.text ?? "" } : undefined;
}

function attentionOfRow(row: PanelRow, members: readonly TeamMember[]): TeamAttention {
  const sessionId = row.session_id || undefined;
  const question = row.code === "question";
  return {
    id: row.id,
    code: row.code && ATTENTION_CODES.has(row.code) ? (row.code as TeamAttentionCode) : "other",
    title: row.title,
    // The second line of a question is its author.
    detail: question ? undefined : row.subtitle || undefined,
    member:
      (question && row.subtitle) ||
      members.find(
        member => member.role === "member" && sessionId && member.sessionId === sessionId
      )?.name,
    sessionId,
    since: timeOf(row.since),
    // The cause of a message that nobody got is a code of the host. The second line has the names.
    cause: row.code === "undelivered" ? undefined : causeOf(row.cause),
    answer: question ? answerOf(row) : undefined,
    actions: row.actions ?? [],
  };
}

/** The kinds of the program items in an `attention` block. */
const ITEM_CODE: Readonly<Record<string, TeamAttentionCode>> = {
  failed: "member_stopped",
  failed_add: "member_stopped",
  limit: "limit",
  stall: "quiet",
};

function attentionOfItem(item: PanelItem): TeamAttention {
  return {
    id: item.id || item.text || "",
    code: ITEM_CODE[item.kind ?? ""] ?? "other",
    title: item.text ?? "",
    member: item.author || undefined,
    sessionId: item.spans?.find(span => span.type === "session")?.id,
    since: timeOf(item.since),
    actions: item.actions ?? [],
  };
}

/**
 * The items of the program, in its order (R4). An `attention` block can also have items. They show
 * when no `needs` list replaces them.
 */
export function wireAttention(
  blocks: readonly PanelBlock[] | undefined,
  members: readonly TeamMember[]
): readonly TeamAttention[] {
  const lists = blocksOf(blocks, "needs", LIST_BLOCKS);
  if (lists.length > 0) {
    return lists.flatMap(block =>
      (block.groups ?? []).flatMap(group => group.rows.map(row => attentionOfRow(row, members)))
    );
  }
  return (blocks ?? []).flatMap(block =>
    block.type === "attention" ? (block.items ?? []).map(attentionOfItem) : []
  );
}

/** Sessions with a request that the operator answers in the panel. */
export function wireAskSessions(blocks: readonly PanelBlock[] | undefined): readonly string[] {
  return (blocks ?? []).flatMap(block =>
    block.type === "attention" ? (block.sessions ?? []) : []
  );
}

export function wireTokens(
  blocks: readonly PanelBlock[] | undefined
): Pick<TeamOverview, "tokens" | "tokensCut"> {
  const lists = blocksOf(blocks, "tokens", LIST_BLOCKS);
  if (lists.length === 0) return {};
  const tokens = lists.flatMap(block =>
    (block.groups ?? []).flatMap(group =>
      group.rows.map(row => ({
        member: row.title || row.id,
        groupId: row.group || group.id || undefined,
        model: row.model || undefined,
        state: workStateOf(row.status),
        tokens: row.tokens ?? undefined,
        unassigned: row.code === "unassigned" || undefined,
      }))
    )
  );
  return { tokens, tokensCut: lists.some(block => block.truncated) || undefined };
}
