import {
  sessionIdOfWindowInstanceKey,
  sessionWindowRouteComputer,
} from "../lib/session-window-identity";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { shallowEqual } from "@xstate/store";
import { useEffect, useSyncExternalStore } from "react";

import { useDebouncedValue } from "@/hooks/use-debounced-input";
import {
  getSessionDisplayTitle,
  useSessionAgentLabelOf,
  type SessionAgentLabelOf,
  linkNumber,
  useRemoteSessionsFanout,
  useSessionCatalog,
  useSessionMoveToComputerOffered,
  useSessionSameSetupOffered,
  type SessionPayload,
} from "@/systems/session";
import { type ProfileOwner, useProfileReadScope } from "@/systems/profiles";
import {
  DESTINATION_COPY,
  SHELL_WORKTREE_SCOPE,
  useScopedWorktreeFilter,
  useWorktreeAggregate,
  useWorktrees,
  type DataScope,
  type WorktreeNestEntry,
} from "@/systems/workspace";

import { getOsAppDescriptor, osAppId } from "../lib/app-catalog";
import { isNeedsYouSession } from "../lib/attention-model";
import type { OsAppId, OsWindowRoute, OsDesktopRuntimeStore } from "../lib/os-types";
import {
  pruneWindowSlotStores,
  subscribeWindowSlotRegistry,
  windowSlotRegistryVersion,
  windowSlotSnapshot,
} from "../lib/window-slot-registry";
import { composePaletteSessionPage, keepServerSessions } from "../lib/palette-session-filters";
import {
  LINK_COMMAND,
  MOVE_TO_COMPUTER_COMMAND,
  MOVE_UNDER_COMMAND,
  SAME_SETUP_COMMAND,
} from "../lib/palette-session-commands";
import {
  groupWorktreeAggregate,
  mergeRemotePaletteSessions,
  projectPaletteWorktrees,
} from "../lib/palette-remote-sessions";
export { groupWorktreeAggregate };
import { applyPaletteWorktreeSelection } from "../lib/os-palette-worktree-selection";
import { useDesktop } from "./use-desktop";
import type { CmdPaletteRankSignals } from "../lib/cmd-palette-types";
import { normalizeRankingText } from "../lib/ranking/normalize";
import { rankCandidates } from "../lib/ranking/rank";

export interface OsPaletteTabResult {
  windowId: string;
  app: OsAppId;
  label: string;
  desktopName: string;
  needsInput: boolean;
}

export interface OsPaletteSessionResult {
  sessionId: string;
  busy?: boolean;
  title: string;
  agentName: string;
  workspaceId: string;
  workspaceLabel?: string;
  owner?: ProfileOwner;
  /** `#944` when the search named this session's lead pull request. */
  pullRequestLabel?: string;
  computerId?: string;
  computerName?: string;
  computerOffline?: boolean;
  route: OsWindowRoute;
}

export interface OsPaletteEntities {
  readonly sessions: readonly OsPaletteSessionResult[];
  readonly sessionTotal: number;
  /** Every open tab across windows and desktops (US-021); empty hides the group. */
  readonly tabs: readonly OsPaletteTabResult[];
  readonly tabTotal: number;
  /** Ready worktrees only: scoping is the sole action, and a pending entry cannot receive work. */
  readonly worktrees: readonly OsPaletteWorktreeResult[];
  readonly worktreeTotal: number;
  selectWorktree(entry: OsPaletteWorktreeResult): void;
  /** The focused session, when the query reaches its link command. */
  readonly linkSessionId?: string | null;
  /** The focused session, when the query reaches its Move under… command. */
  readonly moveSessionId?: string | null;
  /** The focused session, when the query reaches its New session with same setup command. */
  readonly sameSetupSessionId?: string | null;
  /** The focused session, when the query reaches its Continue on another computer command. */
  readonly moveToComputerSessionId?: string | null;
}

export interface OsPaletteWorktreeResult extends WorktreeNestEntry {
  readonly workspaceId?: string;
  readonly workspaceLabel?: string;
}

export interface UseOsPaletteEntitiesOptions {
  readonly open: boolean;
  readonly activeWorkspaceId: string | null;
  /** `null` while the destination is unsettled: no session read runs. */
  readonly dataScope: DataScope | null;
  /** The empty tab being replaced, so it never offers itself as a destination. */
  readonly destinationWindowId: string | null;
  readonly destination: boolean;
  readonly query: string;
  readonly signals: CmdPaletteRankSignals | null;
  readonly workspaces: ReadonlyArray<{ id: string; name: string }>;
}

function rankEntityRows<T>(
  rows: readonly T[],
  identify: (row: T) => { id: string; label: string; keywords?: readonly string[] },
  group: string,
  query: string,
  signals: CmdPaletteRankSignals | null,
  keepEmptyQuery: boolean
): { rows: readonly T[]; total: number } {
  if (signals === null) {
    const needle = normalizeRankingText(query).text;
    const matched =
      needle === ""
        ? rows
        : rows.filter(row => {
            const identity = identify(row);
            return [identity.id, identity.label, ...(identity.keywords ?? [])].some(value =>
              normalizeRankingText(value).text.includes(needle)
            );
          });
    return { rows: matched, total: matched.length };
  }
  const normalizedLength = query.trim().normalize("NFKD").length;
  if (normalizedLength < signals.weights.min_entity_query_length) {
    return keepEmptyQuery ? { rows, total: rows.length } : { rows: [], total: 0 };
  }
  if (normalizedLength > signals.weights.max_query_length) return { rows: [], total: 0 };
  const ranked = rankCandidates(
    query,
    rows.map(row => {
      const identity = identify(row);
      return {
        stableKey: `${group}:${identity.id}`,
        id: identity.id,
        label: identity.label,
        group,
        keywords: identity.keywords,
        subtype: group === "Tabs" ? ("tab" as const) : ("path" as const),
        row,
      };
    }),
    signals
  );
  return {
    rows: ranked
      .slice(0, signals.weights.entity_section_visible_cap)
      .map(candidate => candidate.candidate.row),
    total: ranked.length,
  };
}

/** The session the focused window shows, for commands that act on it. */
function focusedSessionId(state: Pick<OsDesktopRuntimeStore, "focusedId" | "windows">) {
  const focused = state.focusedId === null ? undefined : state.windows[state.focusedId];
  return focused && osAppId(focused.app) === "session" ? focused.instanceKey : null;
}

function paletteFocusOf(state: Pick<OsDesktopRuntimeStore, "focusedId" | "windows">) {
  const route = state.focusedId === null ? undefined : state.windows[state.focusedId]?.route;
  const computerId = sessionWindowRouteComputer(route);
  return {
    worktreeScopeId: state.focusedId ?? SHELL_WORKTREE_SCOPE,
    sessionId: focusedSessionId(state),
    ...(isRemoteComputerId(computerId) ? { remote: true, computerId } : {}),
  };
}

/** Closed palettes ignore focus publications; opening reads the current target. */
export function usePaletteFocus(open: boolean) {
  return useDesktop(state => (open ? paletteFocusOf(state) : null), shallowEqual);
}

/** The focused session, when the query can reach one of its commands from this page. */
function paletteFocusedSessionCommand(
  focusedSession: string | null,
  command: { label: string; keywords: string[] },
  query: string,
  destination: boolean,
  signals: CmdPaletteRankSignals | null
): string | null {
  const candidates = !destination && focusedSession && query.trim() !== "" ? [focusedSession] : [];
  const ranked = rankEntityRows(
    candidates,
    id => ({ id, label: command.label, keywords: command.keywords }),
    "Session",
    query,
    signals,
    false
  );
  return ranked.rows[0] ?? null;
}

/**
 * Entity rows the palette has always carried — sessions, open tabs and ready
 * worktrees — sourced for the projection.
 *
 * They are entities, not commands: the registry describes what the OS can *do*,
 * while these describe what it currently *holds*. The personalization slice
 * generalises this to every daemon domain; the shape here is what it grows from.
 */
export function useOsPaletteEntities({
  open,
  activeWorkspaceId,
  dataScope,
  destinationWindowId,
  destination,
  query,
  signals,
  workspaces,
}: UseOsPaletteEntitiesOptions): OsPaletteEntities {
  const remoteQuery = useDebouncedValue(query.trim());
  const searchPending = remoteQuery !== query.trim();
  const profile = useProfileReadScope();
  const queryEnabled = paletteEntityQueryEnabled(destination, query, signals);
  const focus = usePaletteFocus(open);
  const worktreeScopeId = focus?.worktreeScopeId ?? SHELL_WORKTREE_SCOPE;
  const project = dataScope?.kind === "project";
  const all = dataScope?.kind === "all";
  const worktreesQuery = useWorktrees(activeWorkspaceId, {
    enabled: open && queryEnabled && project && activeWorkspaceId !== null,
  });
  // All projects: one store read for every project's worktrees, never a fan-out.
  const worktreeAggregate = useWorktreeAggregate([], { enabled: open && queryEnabled && all });
  const worktreeListings = groupWorktreeAggregate(worktreeAggregate.data);
  // The shell surface follows the focused window's scope, matching the chip.
  // Only a project binds a worktree, so the filter stays off elsewhere.
  const worktreeFilter = useScopedWorktreeFilter(activeWorkspaceId, worktreeScopeId, {
    enabled: open && project,
  });
  const sessionSearch = paletteSessionSearchAvailability({
    open,
    dataScope,
    destination,
    signals,
    query: remoteQuery,
  });
  const sessions = useSessionCatalog(
    dataScope,
    {
      limit: 100,
      q: remoteQuery,
      search_fields: "title_agent",
      ...(project ? { worktree: worktreeFilter.worktreeId } : {}),
    },
    sessionSearch.local && worktreeFilter.resolved
  );
  const remoteSessions = useRemoteSessionsFanout({
    enabled: sessionSearch.remote,
    filters: { q: remoteQuery, search_fields: "title_agent" },
  });
  const agentLabelOf = useSessionAgentLabelOf({ enabled: open });
  const sessionRows = mergeRemotePaletteSessions(
    projectPaletteSessions(sessions.sessions, profile, agentLabelOf, {
      dataScope,
      workspaces,
      query: remoteQuery,
    }),
    remoteSessions.remoteSessions
  );
  const focusedCommand = (command: { label: string; keywords: string[] }) =>
    paletteFocusedSessionCommand(focus?.sessionId ?? null, command, query, destination, signals);
  const linkSessionId = focusedCommand(LINK_COMMAND);
  const moveSessionId = focus?.remote ? null : focusedCommand(MOVE_UNDER_COMMAND);
  // Only a focused window that can start it listens (a live, local user session).
  const sameSetupCandidate = focus?.remote ? null : focusedCommand(SAME_SETUP_COMMAND);
  const sameSetupOffered = useSessionSameSetupOffered(sameSetupCandidate);
  const sameSetupSessionId = sameSetupOffered ? sameSetupCandidate : null;
  // Only a focused window whose host can start the move listens (`_uiux.md` S1).
  const moveToComputerCandidate = sessionIdOfWindowInstanceKey(
    focusedCommand(MOVE_TO_COMPUTER_COMMAND),
    focus?.computerId
  );
  const moveToComputerOffered = useSessionMoveToComputerOffered(moveToComputerCandidate);
  const moveToComputerSessionId = moveToComputerOffered ? moveToComputerCandidate : null;
  const tabs = usePaletteTabs(open, destinationWindowId, sessions.sessions);

  const worktrees = projectPaletteWorktrees(
    dataScope,
    workspaces,
    worktreeListings,
    worktreesQuery.data
  );
  const rankedRows = rankEntityRows(
    sessionRows,
    row => ({
      id: row.sessionId,
      label: row.title,
      keywords: [row.agentName, ...(row.owner === undefined ? [] : [row.owner.name])],
    }),
    "Sessions",
    remoteQuery,
    signals,
    destination
  );
  const rankedSessions = sessionSearch.queried
    ? keepServerSessions(rankedRows, sessionRows, signals?.weights.entity_section_visible_cap)
    : rankedRows;
  const rankedTabs = rankEntityRows(
    tabs,
    row => ({ id: row.windowId, label: row.label, keywords: [row.desktopName] }),
    "Tabs",
    query,
    signals,
    false
  );
  const rankedWorktrees = rankEntityRows(
    worktrees,
    row => ({ id: row.key, label: row.name, keywords: [row.branch] }),
    "Worktrees",
    query,
    signals,
    false
  );
  return {
    ...composePaletteSessionPage(sessionRows, rankedSessions, searchPending, sessions.paging),
    tabs: rankedTabs.rows,
    tabTotal: rankedTabs.total,
    worktrees: rankedWorktrees.rows,
    worktreeTotal: rankedWorktrees.total,
    linkSessionId,
    moveSessionId,
    sameSetupSessionId,
    moveToComputerSessionId,
    selectWorktree: entry =>
      applyPaletteWorktreeSelection({
        worktreeScopeId,
        activeWorkspaceId,
        entry,
      }),
  };
}

function paletteSessionSearchAvailability({
  open,
  dataScope,
  destination,
  signals,
  query,
}: Pick<UseOsPaletteEntitiesOptions, "open" | "dataScope" | "destination" | "signals" | "query">) {
  const rankedSearch = paletteEntityQueryEnabled(destination, query, signals);
  // The remote catalog can search even when the controller has no local project for ranking.
  const remote = open && dataScope !== null && (rankedSearch || (signals === null && query !== ""));
  return { local: open && rankedSearch, remote, queried: query !== "" && (rankedSearch || remote) };
}

function paletteEntityQueryEnabled(
  destination: boolean,
  query: string,
  signals: CmdPaletteRankSignals | null
): boolean {
  const normalizedLength = query.trim().normalize("NFKD").length;
  return (
    destination ||
    (signals !== null &&
      normalizedLength >= signals.weights.min_entity_query_length &&
      normalizedLength <= signals.weights.max_query_length)
  );
}

/** `#944` when the query is that number and the session's lead carries it; never a guess. */
function namedPullRequest(session: SessionPayload, query: string): string | undefined {
  const lead = session.linked_work?.lead;
  const number = lead ? linkNumber(lead) : null;
  return number !== null && query.replace(/^#/, "") === String(number) ? `#${number}` : undefined;
}

function projectPaletteSessions(
  sessions: readonly SessionPayload[],
  profile: ReturnType<typeof useProfileReadScope>,
  agentLabelOf: SessionAgentLabelOf,
  {
    dataScope,
    workspaces,
    query,
  }: Pick<UseOsPaletteEntitiesOptions, "dataScope" | "workspaces" | "query">
): OsPaletteSessionResult[] {
  const scopedSessions = sessions.map(session => ({
    session,
    // Absent or empty is a User session.
    workspaceId: session.workspace_id ?? "",
  }));
  const sessionRows: OsPaletteSessionResult[] = [];
  const workspaceNameById = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  for (const { session, workspaceId } of scopedSessions) {
    const agentName = session.agent_name?.trim() ?? "";
    if (agentName === "") continue;
    sessionRows.push({
      sessionId: session.id,
      title: getSessionDisplayTitle(session, agentLabelOf),
      agentName,
      workspaceId,
      workspaceLabel:
        dataScope?.kind === "all"
          ? workspaceId === ""
            ? DESTINATION_COPY.user
            : (workspaceNameById.get(workspaceId) ?? workspaceId)
          : undefined,
      owner: profile.aggregate ? profile.ownerOf(session) : undefined,
      pullRequestLabel: namedPullRequest(session, query),
      route: {
        pathname: `/agents/${encodeURIComponent(agentName)}/sessions/${encodeURIComponent(session.id)}`,
        search: {},
      },
    });
  }

  return sessionRows;
}

const noopWindowSlotSubscribe = () => () => undefined;
const closedWindowSlotVersion = () => 0;

/** Reads live tab metadata only while visible; reopening observes the current stores. */
export function usePaletteTabs(
  open: boolean,
  destinationWindowId: string | null,
  sessions: readonly SessionPayload[]
) {
  // A closed palette has no tab rows. Do not wake its entity/query tree for
  // geometry publications; opening reads the current projection immediately.
  const desktopData = useDesktop(
    state => (open ? { desktops: state.desktops, windows: state.windows } : null),
    shallowEqual
  );
  useSyncExternalStore(
    open ? subscribeWindowSlotRegistry : noopWindowSlotSubscribe,
    open ? windowSlotRegistryVersion : closedWindowSlotVersion,
    open ? windowSlotRegistryVersion : closedWindowSlotVersion
  );
  const liveWindowIds = Object.keys(desktopData?.windows ?? {}).join("\0");
  useEffect(() => {
    if (open) pruneWindowSlotStores(new Set(liveWindowIds.split("\0")));
  }, [open, liveWindowIds]);

  const agentLabelOf = useSessionAgentLabelOf({ enabled: open });
  const slots =
    desktopData !== null
      ? new Map(Object.values(desktopData.windows).map(win => [win.id, windowSlotSnapshot(win.id)]))
      : new Map<string, ReturnType<typeof windowSlotSnapshot>>();
  return desktopData === null
    ? []
    : projectPaletteTabs(open, destinationWindowId, sessions, desktopData, slots, agentLabelOf);
}

function projectPaletteTabs(
  open: boolean,
  destinationWindowId: string | null,
  sessions: readonly SessionPayload[],
  desktopData: Pick<OsDesktopRuntimeStore, "desktops" | "windows">,
  slots: ReadonlyMap<string, ReturnType<typeof windowSlotSnapshot>>,
  agentLabelOf: SessionAgentLabelOf
): OsPaletteTabResult[] {
  const tabs: OsPaletteTabResult[] = [];
  if (open) {
    const desktopNames = new Map(desktopData.desktops.map(desktop => [desktop.id, desktop.name]));
    const sessionsById = new Map(sessions.map(session => [session.id, session]));
    for (const win of Object.values(desktopData.windows)) {
      const app = osAppId(win.app);
      if (app === null) continue;
      if (app === "new-tab" && win.id === destinationWindowId) continue;
      const session = win.instanceKey !== null ? sessionsById.get(win.instanceKey) : undefined;
      const slot = slots.get(win.id);
      const label =
        app === "session" && session
          ? getSessionDisplayTitle(session, agentLabelOf)
          : (slot?.tabLabel ??
            (typeof slot?.crumb === "string" ? slot.crumb : getOsAppDescriptor(app).title));
      tabs.push({
        windowId: win.id,
        app,
        label,
        desktopName: desktopNames.get(win.desktopId) ?? "",
        needsInput: session !== undefined && isNeedsYouSession(session),
      });
    }
    tabs.sort((left, right) => left.label.localeCompare(right.label));
  }

  return tabs;
}
