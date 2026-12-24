/** The panel tree that the Swarm program sends, as small as a test needs it (`_dx.md`). */
import type { TeamTabId } from "../../lib/team-run/types";
import type { PanelBlock, PanelEdge, PanelRow, PanelRowGroup, PanelTree } from "../../types";

export function teamTasks(total: number, finished = 0, closed = 0): PanelBlock {
  const segment = (id: string, value: number) => ({ id, label: id, tone: "neutral", value });
  return {
    type: "progress",
    id: "overview-tasks",
    role: "tasks",
    total,
    segments:
      total === 0
        ? undefined
        : [
            segment("finished", finished),
            segment("open", total - finished - closed),
            segment("closed", closed),
          ],
  };
}

export function teamGroupOf(id: string, rows: PanelRow[], title = id): PanelRowGroup {
  return { id, title, count: rows.length, rows };
}

export function teamList(...groups: PanelRowGroup[]): PanelBlock {
  return { type: "list", id: "overview-team", role: "team", groups };
}

export function teamNeeds(...rows: PanelRow[]): PanelBlock {
  return {
    type: "list",
    id: "needs",
    role: "needs",
    groups: [{ id: "needs", title: "Needs you", count: rows.length, rows }],
  };
}

export function teamWaits(...pairs: readonly (readonly [from: string, to: string])[]): PanelBlock {
  const edges: PanelEdge[] = pairs.map(([from, to]) => ({ from, to, weight: 1 }));
  return { type: "graph", id: "waits", role: "waits", nodes: [], edges };
}

const TAB_TITLES: Readonly<Record<TeamTabId, string>> = {
  overview: "Overview",
  activity: "Activity",
  messages: "Conversation",
  members: "Team",
};

/** The blocks that each tab needs for its team view, with no member. */
function requiredBlocks(): Record<TeamTabId, PanelBlock[]> {
  return {
    overview: [teamTasks(0)],
    activity: [{ type: "timeline", id: "entries", role: "entries", range: { from: 1, to: 2 } }],
    messages: [
      {
        type: "feed",
        id: "swarm-messages",
        role: "feed",
        items: [],
        window: { first: 0, last: 0, total: 0, has_earlier: false },
      },
    ],
    members: [{ type: "list", id: "team", role: "team" }],
  };
}

export interface TeamTreeInput {
  header?: Partial<PanelBlock>;
  /** Replaces all blocks of a tab. */
  blocks?: Partial<Record<TeamTabId, PanelBlock[]>>;
  deferred?: readonly TeamTabId[];
}

/** Without an input, it is the smallest tree of the team presentation. */
export function teamTree({ header, blocks, deferred = [] }: TeamTreeInput = {}): PanelTree {
  const all = { ...requiredBlocks(), ...blocks };
  const tab = (id: TeamTabId) =>
    deferred.includes(id)
      ? { id, title: TAB_TITLES[id], blocks: [], deferred: true }
      : { id, title: TAB_TITLES[id], blocks: all[id] };
  return {
    protocol_version: 1,
    presentation: "team",
    header: {
      type: "header",
      id: "sw_1",
      title: "Nightly build",
      state: { code: "open", word: "Working", tone: "neutral" },
      ...header,
    },
    tabs: [tab("overview"), tab("activity"), tab("messages"), tab("members")],
  };
}
