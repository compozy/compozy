import {
  SESSION_ATTENTION_GROUP_IDS,
  sessionAttentionGroup,
  type SessionAttentionGroupId,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import { ALL_PROJECTS_ID } from "@/data/session-summary";
import type { SessionSummary } from "@/data/sessions";

import { needsYouLabel, projectName } from "../session-status";
import { sharedLabelGroups, type SharedLabelGroup } from "./session-label-groups";
import { listsAgents } from "./session-agent-rows";
import type { ComputerSessions } from "./session-list-model";
import {
  agentThreads,
  listedSessions,
  sessionThreads,
  strongestSignal,
  type ChildSignal,
  type ListedSession,
  type SessionMatch,
  type SessionThread,
} from "./session-threads";
import { DEFAULT_VIEW, type AlwaysOnPlacement, type SessionView } from "./session-view";

export interface SessionSection {
  /** Stays the same while the section exists, so its fold does too. */
  key: string;
  kind: "pinned" | "computer" | "group" | "agents";
  /** Null for the only section of a list without groups. */
  title: string | null;
  /** The color of a label. */
  color: string | null;
  /** The threads that show as rows. The agents of `agents` have their own count. */
  count: number;
  /** The strongest state in the section. A folded header shows it. */
  signal: ChildSignal | null;
  threads: SessionThread[];
  /** The groups of a computer. */
  sections: SessionSection[];
  /** Another section can have the same thread, because a session can have two labels of a group. */
  repeats: boolean;
  /** The always-on agents that the view takes out of the rows. Null without one. */
  agents: SectionAgents | null;
}

export interface SectionAgents {
  placement: Exclude<AlwaysOnPlacement, "inline">;
  section: SessionSection;
}

/** What the view menu can offer for the sessions on the phone. */
export interface SessionViewChoices {
  /** The sessions belong to more than one profile. */
  profiles: boolean;
  labelGroups: SharedLabelGroup[];
  /** More than one computer is in view. */
  computers: boolean;
}

export function viewChoices(
  computers: readonly ComputerSessions[],
  locale: Locale
): SessionViewChoices {
  const profiles = new Set(
    computers.flatMap(({ sessions }) => sessions.flatMap(({ profile_name: name }) => name ?? []))
  );
  return {
    profiles: profiles.size > 1,
    labelGroups: sharedLabelGroups(computers, locale),
    computers: computers.length > 1,
  };
}

/** The view that the list can draw now. A choice that has no sessions to act on waits. */
export function appliedView(view: SessionView, choices: SessionViewChoices): SessionView {
  const known = (key: string | null) =>
    choices.labelGroups.some(group => group.key === key) ? key : null;
  return {
    ...view,
    labelSort: known(view.labelSort),
    labelGroup: known(view.labelGroup),
    groupBy: view.groupBy === "profile" && !choices.profiles ? DEFAULT_VIEW.groupBy : view.groupBy,
    computers: choices.computers ? view.computers : DEFAULT_VIEW.computers,
  };
}

/** A group before it has its threads. */
interface Group {
  id: string;
  title: string;
  color?: string;
  /** The place of the group. Equal places sort by title. */
  rank: number;
}

const LAST = Number.MAX_SAFE_INTEGER;

/** The ID of the group for a missing value. A real name has a prefix, so "none" is also a name. */
const NO_VALUE = "none";
const valueId = (value: string) => `is:${value}`;

const noValue = (value: string, locale: Locale) => m.mobile_list_no_value({ value }, { locale });

/** One key for the same project on every computer. No language changes it. */
export const projectKey = (session: SessionSummary): string | null =>
  session.workspace_id === ALL_PROJECTS_ID ? ALL_PROJECTS_ID : (session.workspace_name ?? null);

/** The place of each project: the first computer that has it decides. */
function projectRanks(computers: readonly ComputerSessions[]): ReadonlyMap<string, number> {
  const ranks = new Map([[ALL_PROJECTS_ID, -1]]);
  for (const { projects = [] } of computers) {
    for (const { name } of projects) if (!ranks.has(name)) ranks.set(name, ranks.size);
  }
  return ranks;
}

const attentionGroup = ({ session }: ListedSession) => sessionAttentionGroup(session);

/** A thread goes where its most urgent session belongs. */
function statusOf({ root, children }: SessionThread): SessionAttentionGroupId {
  const asks = (row: ListedSession) =>
    attentionGroup(row) === "needs_you" && row.signal.glyph === "attention";
  if (attentionGroup(root) === "needs_you" || children.some(asks)) return "needs_you";
  const works = (row: ListedSession) => attentionGroup(row) === "working";
  return works(root) || children.some(works) ? "working" : "recent";
}

function statusTitle(id: SessionAttentionGroupId, locale: Locale): string {
  switch (id) {
    case "needs_you":
      return needsYouLabel(locale);
    case "working":
      return m.mobile_list_working({}, { locale });
    case "recent":
      return m.mobile_list_recent({}, { locale });
  }
}

/** Every label of the group that the thread has, or "No {group}". */
function labelGroupsOf({ root }: SessionThread, group: SharedLabelGroup, locale: Locale): Group[] {
  const labels = root.labels.filter(label => label.group === group.key);
  if (labels.length === 0) {
    return [{ id: NO_VALUE, title: noValue(group.title, locale), rank: LAST }];
  }
  return labels.map(({ key, name, color, archived }) => {
    const place = group.labels.findIndex(label => label.key === key);
    // An archived label is not in the catalog. Its group comes after the others.
    const rank = archived || place < 0 ? LAST - 1 : place;
    return { id: `label:${archived ? "archived:" : ""}${key}`, title: name, color, rank };
  });
}

type Grouping = (thread: SessionThread) => Group[];

/** Null for a list without groups. */
function groupingOf(
  view: SessionView,
  computers: readonly ComputerSessions[],
  choices: SessionViewChoices,
  locale: Locale
): Grouping | null {
  const labelGroup = choices.labelGroups.find(group => group.key === view.labelGroup);
  if (labelGroup) return thread => labelGroupsOf(thread, labelGroup, locale);
  switch (view.groupBy) {
    case "none":
      return null;
    case "project": {
      const ranks = projectRanks(computers);
      const none = noValue(m.mobile_list_project({}, { locale }), locale);
      return ({ root: { session } }) => {
        const key = projectKey(session);
        if (key === null) return [{ id: NO_VALUE, title: none, rank: LAST }];
        const title = projectName(session, locale) ?? key;
        return [{ id: valueId(key), title, rank: ranks.get(key) ?? LAST - 1 }];
      };
    }
    case "profile": {
      const none = noValue(m.mobile_list_profile({}, { locale }), locale);
      return ({ root: { session } }) => {
        const name = session.profile_name;
        return [
          name
            ? { id: valueId(name), title: name, rank: 0 }
            : { id: NO_VALUE, title: none, rank: LAST },
        ];
      };
    }
    case "status":
      return thread => {
        const id = statusOf(thread);
        const rank = SESSION_ATTENTION_GROUP_IDS.indexOf(id);
        return [{ id, title: statusTitle(id, locale), rank }];
      };
  }
}

const rowsOf = (threads: readonly SessionThread[]) =>
  threads.flatMap(({ root, children }) => [root, ...children]);

/** The view takes the agents out of the rows in this way. Null leaves every agent in its row. */
interface AgentsApart {
  placement: SectionAgents["placement"];
  title: string;
  has(thread: SessionThread): boolean;
}

/** Takes the agents of a section out of its rows. */
function withAgentsApart(
  input: SectionInput,
  apart: AgentsApart | null,
  count = (threads: readonly SessionThread[]) => threads.length
): SessionSection {
  const agents = apart ? input.threads.filter(apart.has) : [];
  const threads = apart ? input.threads.filter(thread => !apart.has(thread)) : input.threads;
  return section({
    ...input,
    threads,
    count: count(threads),
    // A folded section also hides its agents.
    signal: strongestSignal(rowsOf(input.threads)),
    agents:
      apart && agents.length > 0
        ? {
            placement: apart.placement,
            section: section({
              key: `${input.key}/always-on`,
              kind: "agents",
              title: apart.title,
              threads: agents,
              repeats: input.repeats,
            }),
          }
        : null,
  });
}

type SectionInput = Pick<SessionSection, "key" | "kind" | "title" | "threads"> &
  Partial<SessionSection>;

function section(input: SectionInput): SessionSection {
  return {
    color: null,
    count: input.threads.length,
    signal: strongestSignal(rowsOf(input.threads)),
    sections: [],
    repeats: false,
    agents: null,
    ...input,
  };
}

function groupSections(
  threads: readonly SessionThread[],
  grouping: Grouping | null,
  {
    prefix,
    view,
    title,
    apart,
  }: { prefix: string; view: SessionView; title: string | null; apart: AgentsApart | null }
): SessionSection[] {
  if (threads.length === 0) return [];
  if (!grouping) {
    const all = { key: `${prefix}all`, kind: "group" as const, title, threads: [...threads] };
    return [withAgentsApart(all, apart)];
  }
  const axis = view.labelGroup ?? view.groupBy;
  const found = new Map<string, { group: Group; threads: SessionThread[] }>();
  for (const thread of threads) {
    for (const group of grouping(thread)) {
      const known = found.get(group.id);
      if (known) known.threads.push(thread);
      else found.set(group.id, { group, threads: [thread] });
    }
  }
  return [...found.values()]
    .sort(
      ({ group: left }, { group: right }) =>
        left.rank - right.rank || left.title.localeCompare(right.title)
    )
    .map(({ group, threads: own }) =>
      withAgentsApart(
        {
          key: `${prefix}${axis}:${group.id}`,
          kind: "group",
          title: group.title,
          color: group.color ?? null,
          threads: own,
          repeats: view.labelGroup !== null,
        },
        apart,
        // "Working 3" counts the sessions that work, not the finished children that show with them.
        axis === "status"
          ? shown => rowsOf(shown).filter(row => attentionGroup(row) === group.id).length
          : undefined
      )
    );
}

interface SectionsInput {
  view: SessionView;
  computers: readonly ComputerSessions[];
  choices: SessionViewChoices;
  apart: AgentsApart | null;
  /** The shelf has no "Pinned": an agent keeps its place in its group. */
  shelf: boolean;
  locale: Locale;
}

/** Pinned first, then the groups, inside their computers when the view separates them. */
function sessionSections(
  threads: readonly SessionThread[],
  { view, computers, choices, apart, shelf, locale }: SectionsInput
): SessionSection[] {
  const isPinned = (thread: SessionThread) =>
    !shelf && Boolean(thread.root.session.pinned_at) && !apart?.has(thread);
  const pinned = threads.filter(isPinned);
  const others = threads.filter(thread => !isPinned(thread));
  const grouping = groupingOf(view, computers, choices, locale);
  const separate = choices.computers && view.computers === "separate";
  const first =
    pinned.length > 0
      ? [
          section({
            key: "pinned",
            kind: "pinned",
            title: m.mobile_list_pinned({}, { locale }),
            threads: pinned,
          }),
        ]
      : [];
  if (!separate) {
    // Without groups, only the pinned sessions need a title that ends them.
    const title = first.length > 0 ? m.mobile_list_sessions({}, { locale }) : null;
    return [...first, ...groupSections(others, grouping, { prefix: "", view, title, apart })];
  }
  return [
    ...first,
    ...computers.flatMap(({ computer: { computer } }) => {
      const own = others.filter(({ root }) => root.ref.computerId === computer.id);
      if (own.length === 0) return [];
      const options = { prefix: `${computer.id}/`, view, title: null, apart };
      return [
        section({
          key: `computer:${computer.id}`,
          kind: "computer",
          title: computer.name,
          threads: own,
          count: apart ? own.filter(thread => !apart.has(thread)).length : own.length,
          sections: groupSections(own, grouping, options),
        }),
      ];
    }),
  ];
}

/** Words also find sessions outside the list. They go last, each kind in a section of its own. */
function foundOutside(threads: readonly SessionThread[], locale: Locale) {
  const archived: SessionThread[] = [];
  const later: SessionThread[] = [];
  const listed: SessionThread[] = [];
  for (const thread of threads) {
    const rows = rowsOf([thread]);
    if (rows.every(({ session }) => session.archived_at)) archived.push(thread);
    else if (rows.every(({ session }) => session.later || session.archived_at)) later.push(thread);
    else listed.push(thread);
  }
  const outside = [
    { key: "later", title: m.mobile_list_later({}, { locale }), threads: later },
    { key: "archived", title: m.mobile_list_archived_sessions({}, { locale }), threads: archived },
  ]
    .filter(({ threads: own }) => own.length > 0)
    .map(input => section({ ...input, kind: "group" }));
  return { listed, outside };
}

export interface SessionLayoutInput {
  /** The computers that the filter keeps. */
  computers: readonly ComputerSessions[];
  /** Null keeps every session. */
  match: SessionMatch | null;
  view: SessionView;
  /** The list shows only the always-on agents. */
  shelf?: boolean;
  /** The user typed words. */
  searching?: boolean;
  now: Date;
  locale: Locale;
}

/** The sections of the list, from the loaded sessions to the threads in their order. */
export function sessionLayout({
  computers,
  match,
  view: chosen,
  shelf = false,
  searching = false,
  now,
  locale,
}: SessionLayoutInput): SessionSection[] {
  const shown = shelf ? computers.filter(listsAgents) : computers;
  const choices = viewChoices(shown, locale);
  const view = appliedView(chosen, choices);
  const listed = listedSessions(shown, now, locale);
  const input = { view, computers: shown, choices, shelf, locale };
  if (shelf) {
    return sessionSections(agentThreads(listed, match, view), { ...input, apart: null });
  }
  const threads = sessionThreads(listed, match, view);
  // A match and a label group can name an agent, so its row stays with the others.
  const placement = match || view.labelGroup ? "inline" : view.alwaysOn;
  const withAgents = new Set(shown.filter(listsAgents).map(entry => entry.computer.computer.id));
  const apart: AgentsApart | null =
    placement === "inline"
      ? null
      : {
          placement,
          title: m.mobile_list_always_on_agents({}, { locale }),
          has: ({ root }) => root.agent !== null && withAgents.has(root.ref.computerId),
        };
  if (!searching) return sessionSections(threads, { ...input, apart });
  const { listed: own, outside } = foundOutside(threads, locale);
  return [...sessionSections(own, { ...input, apart }), ...outside];
}
