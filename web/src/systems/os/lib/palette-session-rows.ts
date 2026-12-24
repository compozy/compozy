import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";

import type { ProfileOwner } from "@/systems/profiles";
import {
  getSessionDisplayTitle,
  linkNumber,
  sessionRowKey,
  sessionSearchDestination,
  sessionSearchListView,
  sessionSearchMessageView,
  sessionSearchTargetView,
  sessionSearchTitleView,
  type SessionPayload,
  type SessionSearchComputer,
  type SessionSearchDestination,
  type SessionSearchResults,
  type SessionSearchResultView,
  type SessionSearchRowContext,
} from "@/systems/session";
import { destinationCopy, type DataScope } from "@/systems/workspace";

import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";

/** A session as the palette opens it, with the content of its result row. */
export interface PaletteSearchResult extends OsPaletteSessionResult {
  /** The profile that owns the session, for a read of its conversation. */
  readonly profile: string;
  readonly view: SessionSearchResultView;
  /** The best message of a session whose title matched. It can be in a child session. */
  readonly match?: SessionSearchDestination;
}

/** `#944` when the query is that number and the session's lead carries it; never a guess. */
function namedPullRequest(session: SessionPayload, query: string): string | undefined {
  const lead = session.linked_work?.lead;
  const number = lead ? linkNumber(lead) : null;
  return number !== null && query.replace(/^#/, "") === String(number) ? `#${number}` : undefined;
}

export interface ProjectPaletteSessionsOptions {
  readonly agentLabelOf: SessionAgentLabelOf;
  /** The scope the sessions were read from. Every project names the project of each row. */
  readonly dataScope: DataScope | null;
  readonly locale: Locale;
  /** Absent outside the aggregate profile lens, where one owner needs no name. */
  readonly ownerOf?: (session: SessionPayload) => ProfileOwner;
  readonly query: string;
  readonly workspaces: ReadonlyArray<{ id: string; name: string }>;
}

function sessionPathname(agentName: string, sessionId: string): string {
  return `/agents/${encodeURIComponent(agentName)}/sessions/${encodeURIComponent(sessionId)}`;
}

/** The project of a row of this computer. Absent while every row has the same one. */
function projectLabels({
  dataScope,
  locale,
  workspaces,
}: Pick<ProjectPaletteSessionsOptions, "dataScope" | "locale" | "workspaces">) {
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  return (workspaceId: string) => {
    if (dataScope?.kind !== "all") return undefined;
    // Absent or empty is a User session.
    return workspaceId === ""
      ? destinationCopy(locale).user
      : (names.get(workspaceId) ?? workspaceId);
  };
}

export function projectPaletteSessions(
  sessions: readonly SessionPayload[],
  options: ProjectPaletteSessionsOptions
): OsPaletteSessionResult[] {
  const { agentLabelOf, locale, ownerOf, query } = options;
  const projectLabel = projectLabels(options);
  const rows: OsPaletteSessionResult[] = [];
  for (const session of sessions) {
    const agentName = session.agent_name?.trim() ?? "";
    if (agentName === "") continue;
    const workspaceId = session.workspace_id ?? "";
    rows.push({
      sessionId: session.id,
      title: getSessionDisplayTitle(session, agentLabelOf, locale),
      agentName,
      workspaceId,
      workspaceLabel: projectLabel(workspaceId),
      owner: ownerOf?.(session),
      pullRequestLabel: namedPullRequest(session, query),
      route: { pathname: sessionPathname(agentName, session.id), search: {} },
    });
  }
  return rows;
}

interface SearchRow {
  readonly session: SessionPayload;
  readonly computer?: SessionSearchComputer;
}

/** What each result needs to open its session, and what the search does not know about its row. */
function searchRowReader(options: ProjectPaletteSessionsOptions) {
  const { agentLabelOf, locale, ownerOf, query } = options;
  const projectLabel = projectLabels(options);
  return ({ session, computer }: SearchRow) => {
    const agentName = session.agent_name?.trim() || (computer ? "general" : "");
    const workspaceId = session.workspace_id ?? "";
    const place = computer
      ? computer.offline
        ? m.shell_commands_offline({ computerName: computer.name }, { locale })
        : computer.name
      : projectLabel(workspaceId);
    // The owners and the agent names that this page knows are the ones of this computer.
    const owner = computer ? undefined : ownerOf?.(session);
    const labelOf = computer ? undefined : agentLabelOf;
    const pullRequestLabel = namedPullRequest(session, query);
    const context: SessionSearchRowContext = {
      agentLabelOf: labelOf,
      locale,
      owner,
      place,
      pullRequestLabel,
    };
    const target: Omit<PaletteSearchResult, "view"> = {
      sessionId: session.id,
      profile: session.profile_name,
      title: getSessionDisplayTitle(session, labelOf, locale),
      agentName,
      workspaceId,
      workspaceLabel: place,
      owner,
      pullRequestLabel,
      ...(computer
        ? {
            computerId: computer.id,
            computerName: computer.name,
            computerOffline: computer.offline,
          }
        : {}),
      route: {
        pathname: sessionPathname(agentName, session.id),
        search: computer ? { computer: computer.id } : {},
      },
    };
    return { context, target };
  };
}

/** One row for each session of each computer. The first one is the best. */
function eachSession<T extends SearchRow>(rows: readonly T[]): T[] {
  const seen = new Set<string>();
  return rows.filter(({ session, computer }) => {
    const key = sessionRowKey({ sessionId: session.id, computerId: computer?.id });
    if (seen.has(key)) return false;
    seen.add(key);
    // Without an agent there is no route to open.
    return computer !== undefined || Boolean(session.agent_name?.trim());
  });
}

/** Sessions that the text names, in the order of the search. */
export function projectPaletteTitleResults(
  results: Pick<SessionSearchResults, "sessions" | "query">,
  options: ProjectPaletteSessionsOptions
): PaletteSearchResult[] {
  const read = searchRowReader(options);
  return eachSession(results.sessions).map(row => {
    const { context, target } = read(row);
    const { session, match } = row;
    return {
      ...target,
      view: sessionSearchTitleView(row, context),
      ...(match
        ? { match: sessionSearchDestination({ session, match }, options.query, results.query) }
        : {}),
    };
  });
}

/** A row that opens the session of its match, which can be a child, at that place. */
function atMatch(
  target: Omit<PaletteSearchResult, "view">,
  { sessionId, agentName, find }: SessionSearchDestination
): Omit<PaletteSearchResult, "view"> {
  const agent = agentName || target.agentName;
  return {
    ...target,
    sessionId,
    agentName: agent,
    find,
    route: { ...target.route, pathname: sessionPathname(agent, sessionId) },
  };
}

/** Sessions where the text is in a message. Each one opens at that message. */
export function projectPaletteMessageResults(
  results: Pick<SessionSearchResults, "messages" | "query">,
  options: ProjectPaletteSessionsOptions
): PaletteSearchResult[] {
  const read = searchRowReader(options);
  return eachSession(results.messages).map(row => {
    const { context, target } = read(row);
    return {
      ...atMatch(target, sessionSearchDestination(row, options.query, results.query)),
      view: sessionSearchMessageView(row, context),
    };
  });
}

/** Sessions that used a file or ran a command. Each one opens at the last use. */
export function projectPaletteTargetResults(
  results: Pick<SessionSearchResults, "targets" | "query">,
  options: ProjectPaletteSessionsOptions
): PaletteSearchResult[] {
  const read = searchRowReader(options);
  return eachSession(results.targets).map(row => {
    const { context, target } = read(row);
    return {
      ...atMatch(target, sessionSearchDestination(row, options.query, results.query)),
      view: sessionSearchTargetView(row, results.query, context),
    };
  });
}

/** Sessions that a list shows without a text. */
export function projectPaletteListResults(
  sessions: readonly SessionPayload[],
  options: ProjectPaletteSessionsOptions
): PaletteSearchResult[] {
  const read = searchRowReader(options);
  return sessions.map(session => {
    const { context, target } = read({ session });
    return { ...target, view: sessionSearchListView(session, context) };
  });
}
