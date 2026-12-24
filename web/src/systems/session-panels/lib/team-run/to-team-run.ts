/** The one mapper from the panel tree to the model that every team view reads. */
import type { PanelAction, PanelBlock, PanelTab, PanelTree } from "../../types";
import { toTeamActivity } from "./activity";
import type { TeamDelivery, TeamUsage } from "./overview-types";
import type { TeamTabInfo } from "./tab-types";
import type {
  TeamActivity,
  TeamControls,
  TeamMember,
  TeamOutcome,
  TeamOverview,
  TeamPauseCause,
  TeamResult,
  TeamRun,
  TeamRunState,
  TeamTabId,
  TeamTasks,
} from "./types";
import {
  blockOf,
  blocksOf,
  countOf,
  hasTeamBlocks,
  isTeamTabId,
  partRef,
  textOf,
  timeOf,
  type WireContext,
} from "./wire";
import { wireConversation, wireImages } from "./wire-feed";
import {
  wireAskSessions,
  wireAttention,
  wireTeam,
  wireTokens,
  withActivityMembers,
  type WireTeam,
} from "./wire-members";
import { wireRun, wireTimeSplit, wireWaits } from "./wire-timeline";

/** The program answers `part` events when it lists this handler. */
export const PANEL_PART_HANDLER = "part";

export interface ToTeamRunOptions {
  /** The handlers of the latest frame. */
  handlers?: readonly string[];
  /** The last blocks of each tab in this view session. The newest tab is the last entry. */
  cached?: ReadonlyMap<string, readonly PanelBlock[]>;
}

/** The blocks that each view reads. A tab that draws with the standard renderer has none. */
type TabBlocks = Partial<Record<TeamTabId, readonly PanelBlock[]>>;

interface WireTabs {
  tabs: readonly TeamTabInfo[];
  blocks: TabBlocks;
  /** Tabs with content, from the freshest to the oldest. */
  fresh: readonly TeamTabId[];
}

/** Why the tab has less content, in the words of the program. */
function noticeOf(blocks: readonly PanelBlock[] | undefined): string | undefined {
  return blockOf(blocks, "notice", "text")?.text || undefined;
}

function wireTab(
  id: TeamTabId,
  tab: PanelTab,
  cached: readonly PanelBlock[] | undefined
): { info: TeamTabInfo; blocks?: readonly PanelBlock[] } {
  const info = { id, title: tab.title, badge: tab.badge ?? undefined, unread: tab.unread ?? false };
  if (!tab.deferred) {
    const notice = noticeOf(tab.blocks);
    if (hasTeamBlocks(id, tab)) {
      return { info: { ...info, status: "ready", notice }, blocks: tab.blocks };
    }
    const cut = notice !== undefined && tab.blocks.length === 1;
    return { info: { ...info, status: cut ? "cut" : "standard", notice } };
  }
  const held = cached && hasTeamBlocks(id, { ...tab, blocks: [...cached] }) ? cached : undefined;
  return {
    info: { ...info, status: held ? "stale" : "loading", notice: noticeOf(held) },
    blocks: held,
  };
}

function wireTabs(tree: PanelTree, cached: ToTeamRunOptions["cached"]): WireTabs {
  const tabs: TeamTabInfo[] = [];
  const blocks: TabBlocks = {};
  for (const tab of tree.tabs ?? []) {
    if (!isTeamTabId(tab.id)) continue;
    const wire = wireTab(tab.id, tab, cached?.get(tab.id));
    tabs.push(wire.info);
    if (wire.blocks) blocks[tab.id] = wire.blocks;
  }
  const age = [...(cached?.keys() ?? [])];
  const rank = (tab: TeamTabInfo) => (tab.status === "ready" ? age.length : age.indexOf(tab.id));
  const held = tabs.filter(tab => blocks[tab.id]).sort((a, b) => rank(b) - rank(a));
  return { tabs, blocks, fresh: held.map(tab => tab.id) };
}

/** The freshest roster. Activity adds the members that joined after it, or all members without one. */
function wireMembers({ blocks, fresh }: WireTabs, context: WireContext): WireTeam {
  let team: WireTeam | undefined;
  for (const id of fresh) team ??= wireTeam(blocks[id], context);
  if (team && fresh[0] !== "activity") return team;
  const members = withActivityMembers(team?.members ?? [], blocks.activity, context);
  return { groups: team?.groups ?? [], members };
}

function wireTasks(
  blocks: readonly PanelBlock[] | undefined,
  members: readonly TeamMember[]
): TeamTasks {
  const block = blockOf(blocks, "tasks", "progress");
  if (block) {
    const value = (id: string) => block.segments?.find(segment => segment.id === id)?.value ?? 0;
    return { total: block.total ?? 0, finished: value("finished"), closed: value("closed") };
  }
  const tasks = members.filter(member => member.role === "member");
  return {
    total: tasks.length,
    finished: tasks.filter(member => member.state === "finished").length,
    closed: tasks.filter(member => member.state === "closed").length,
  };
}

const PAUSE_CAUSE: Readonly<Record<string, TeamPauseCause>> = {
  closing: "finishing",
  lead_archived: "lead_archived",
  lead_unavailable: "lead_unavailable",
  limit: "limit",
  // The program knows which history the pause has, and it writes the sentence.
  paused: "other",
};

interface WireState {
  state: TeamRunState;
  pauseCause?: TeamPauseCause;
  sentence?: string;
}

function wireState(header: PanelBlock, empty: boolean): WireState {
  const code = header.state?.code ?? "";
  const pauseCause = PAUSE_CAUSE[code];
  if (pauseCause) return { state: "paused", pauseCause, sentence: header.text || undefined };
  switch (code) {
    case "finished":
      return { state: "finished" };
    case "stalled":
      return { state: "quiet" };
    case "open":
    case "":
      return { state: empty ? "starting" : "open" };
    default:
      return { state: "open", sentence: header.text || header.subtitle || header.state?.word };
  }
}

/** The program names its actions after the swarm, so the end of an ID names the action. */
function wireControls(header: PanelBlock): TeamControls | undefined {
  const actions = [...(header.actions ?? []), ...(header.menu ?? [])];
  if (actions.length === 0) return undefined;
  const named: Pick<TeamControls, "pause" | "resume" | "finish"> = {};
  const other: PanelAction[] = [];
  for (const action of actions) {
    const name = action.id.slice(action.id.lastIndexOf("-") + 1);
    if (name === "pause" || name === "resume" || name === "finish") named[name] = action;
    else other.push(action);
  }
  return { ...named, other };
}

const OUTCOMES: ReadonlySet<string> = new Set<TeamOutcome>(["delivered", "partly", "cancelled"]);

function wireResult(
  header: PanelBlock,
  blocks: readonly PanelBlock[] | undefined,
  context: WireContext
): TeamResult {
  const rows = (role: string) =>
    (blockOf(blocks, role, "list")?.groups ?? []).flatMap(group => group.rows);
  const summary = blockOf(blocks, "summary", "text");
  return {
    outcome:
      header.outcome && OUTCOMES.has(header.outcome) ? (header.outcome as TeamOutcome) : undefined,
    sentence: header.text || undefined,
    links: header.links ?? [],
    proof: header.proof || undefined,
    left: rows("left").map(row => ({
      id: row.id,
      title: row.title,
      detail: row.subtitle || undefined,
      part: partRef(row.part, context),
      handled: row.handled ?? false,
      action: row.actions?.[0],
    })),
    images: wireImages(blocks),
    summary: summary ? textOf(summary, context) : undefined,
    kept: rows("kept").map(row => ({
      member: row.title,
      path: row.headline ?? "",
      reason: row.subtitle ?? "",
    })),
  };
}

function wireOverview(
  blocks: readonly PanelBlock[] | undefined,
  members: readonly TeamMember[]
): TeamOverview | undefined {
  if (!blocks) return undefined;
  const metrics = blockOf(blocks, "tiles", "metric_grid")?.metrics ?? [];
  const metric = (id: string) => countOf(metrics.find(entry => entry.id === id)?.value);
  return {
    tiles: {
      waiting: metric("waiting"),
      workTime: metric("work_time"),
      tokens: metric("tokens"),
      images: metric("images"),
    },
    run: wireRun(blocks, members),
    timeSplit: wireTimeSplit(blocks),
    waits: wireWaits(blocks),
    images: wireImages(blocks),
    ...wireTokens(blocks),
    askSessions: wireAskSessions(blocks),
  };
}

function wireActivity(
  tree: PanelTree,
  blocks: readonly PanelBlock[] | undefined,
  { parts }: WireContext
): TeamActivity | undefined {
  const tab = tree.tabs?.find(entry => entry.id === "activity");
  if (!tab || !blocks) return undefined;
  const activity = toTeamActivity({ ...tab, blocks: [...blocks], deferred: false });
  if (parts || !activity) return activity;
  const marks = activity.timeline.marks.map(mark => ({ ...mark, part: undefined }));
  return {
    ...activity,
    timeline: { ...activity.timeline, marks },
    pairs: activity.pairs.map(pair => ({ ...pair, part: undefined })),
    part: undefined,
    next: undefined,
    pairsPart: undefined,
    pairsNext: undefined,
  };
}

/** The form that changes the limits. The Web opens it as a dialog. */
export function teamLimitsForm(blocks: readonly PanelBlock[] | undefined): PanelBlock | undefined {
  return blockOf(blocks, "limits", "form");
}

function wireLimits(blocks: readonly PanelBlock[] | undefined) {
  const fields = teamLimitsForm(blocks)?.fields ?? [];
  const value = (id: string) => countOf(fields.find(field => field.id === id)?.default);
  return { members: value("live_members"), tokens: value("spend_tokens") };
}

const USAGE: ReadonlySet<string> = new Set(["text", "progress"]);

/** The header has the limit also after the end, when the form of the limits is absent. */
function wireUsage(
  header: PanelBlock,
  tokens: number | undefined,
  limit: number | undefined
): TeamUsage | undefined {
  if (tokens === undefined) return undefined;
  const block = blocksOf(header.blocks, "usage", USAGE)[0];
  return {
    tokens,
    limit: limit ?? block?.total ?? null,
    partial: block?.complete === false || undefined,
  };
}

function wireDelivery(header: PanelBlock): TeamDelivery | undefined {
  const block = blockOf(header.blocks, "delivery", "text");
  const text = block?.text || (block?.spans ?? []).map(span => span.text ?? "").join("");
  return text ? { text, detail: block?.hint || undefined } : undefined;
}

/** `null` for a tree without the hint. The IDs of the tabs never select the team views. */
export function toTeamRun(tree: PanelTree, options: ToTeamRunOptions = {}): TeamRun | null {
  const { header } = tree;
  if (tree.presentation !== "team" || !header) return null;
  const context: WireContext = {
    parts: options.handlers?.includes(PANEL_PART_HANDLER) ?? false,
  };
  const wire = wireTabs(tree, options.cached);
  const { blocks } = wire;
  const { groups, members } = wireMembers(wire, context);
  const tasks = wireTasks(blocks.overview, members);
  const empty = tasks.total === 0 && !members.some(member => member.role === "member");
  const state = wireState(header, empty && blocks.overview !== undefined);
  const finished = state.state === "finished";
  const overview = wireOverview(blocks.overview, members);
  const limits = wireLimits(blocks.overview);
  const history = header.filters ?? [];
  return {
    id: header.id ?? "",
    title: header.title ?? "",
    ...state,
    // The subtitle of a finished swarm is the start of its summary.
    objective: finished ? undefined : header.subtitle || undefined,
    startedAt: timeOf(header.started_at),
    endedAt: timeOf(header.ended_at),
    tasks,
    groups,
    members,
    attention: finished ? [] : wireAttention(blocks.overview, members),
    usage: wireUsage(header, overview?.tiles.tokens, limits.tokens),
    delivery: wireDelivery(header),
    memberLimit: limits.members,
    controls: wireControls(header),
    earlier:
      history.length > 1
        ? history.map(filter => ({ id: filter.id, title: filter.label }))
        : undefined,
    result: finished ? wireResult(header, blocks.overview, context) : undefined,
    tabs: wire.tabs,
    overview,
    activity: wireActivity(tree, blocks.activity, context),
    conversation: wireConversation(
      blockOf(blocks.messages, "feed", "feed"),
      context,
      blockOf(blocks.messages, "composer", "composer")
    ),
    team: blocks.members && {
      run: wireRun(blocks.members, members),
      waits: wireWaits(blocks.members),
    },
  };
}
