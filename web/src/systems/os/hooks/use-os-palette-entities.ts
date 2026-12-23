import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { sessionWindowRouteComputer } from "../lib/session-window-identity";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { shallowEqual } from "@xstate/store";
import { useEffect, useSyncExternalStore } from "react";

import { useDebouncedValue } from "@/hooks/use-debounced-input";
import { useSessionAgentLabelOf, type SessionPayload } from "@/systems/session";
import { type ProfileOwner, useProfileReadScope } from "@/systems/profiles";
import {
  SHELL_WORKTREE_SCOPE,
  useScopedWorktreeFilter,
  useWorktreeAggregate,
  useWorktrees,
  type DataScope,
  type WorktreeNestEntry,
} from "@/systems/workspace";

import { osAppId } from "../lib/app-catalog";
import { isNeedsYouSession } from "../lib/attention-model";
import type { OsAppId, OsWindowRoute, OsDesktopRuntimeStore } from "../lib/os-types";
import {
  pruneWindowSlotStores,
  subscribeWindowSlotRegistry,
  windowSlotRegistryVersion,
  windowSlotSnapshot,
} from "../lib/window-slot-registry";
import { windowSessionLookup } from "../lib/window-session";
import { composePaletteSessionPage, keepServerSessions } from "../lib/palette-session-filters";
import { projectPaletteSessions, type PaletteSessionShelf } from "../lib/palette-session-rows";
import { usePaletteFocusedSessionCommands } from "./use-os-palette-focused-session-commands";
import {
  groupWorktreeAggregate,
  mergeRemotePaletteSessions,
  projectPaletteWorktrees,
} from "../lib/palette-remote-sessions";
export { groupWorktreeAggregate };
import { applyPaletteWorktreeSelection } from "../lib/os-palette-worktree-selection";
import { useDesktop } from "./use-desktop";
import { useOsPaletteSessionRead } from "./use-os-palette-session-read";
import { osWindowTitle } from "./use-os-window-title";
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
  badge?: SessionPayload["badge"];
  updatedAt?: string;
  /** Set on an archived or a Later session, which only a search reaches. */
  shelf?: PaletteSessionShelf;
  computerId?: string;
  computerName?: string;
  computerOffline?: boolean;
  route: OsWindowRoute;
}

/** The session search that the rows on screen answer. */
export interface OsPaletteSessionSearch {
  /** The answer to this text is here, with or without rows. */
  readonly settled: boolean;
  /** One project was searched, so the same text can go to every project. */
  readonly canWiden: boolean;
}

export interface OsPaletteEntities {
  /**
   * Absent when no text searched the sessions. A cleared field keeps it until its rows leave, so
   * an archived or a Later row never loses its mark on the way out.
   */
  readonly sessionSearch?: OsPaletteSessionSearch;
  readonly sessions: readonly OsPaletteSessionResult[];
  readonly sessionTotal: number;
  /** Every open tab across windows and desktops (US-021); empty hides the group. */
  readonly tabs: readonly OsPaletteTabResult[];
  readonly tabTotal: number;
  /** Ready worktrees only: scoping is the sole action, and a pending entry cannot receive work. */
  readonly worktrees: readonly OsPaletteWorktreeResult[];
  readonly worktreeTotal: number;
  selectWorktree(entry: OsPaletteWorktreeResult): void;
  readonly linkSessionId?: string | null;
  readonly moveSessionId?: string | null;
  readonly sameSetupSessionId?: string | null;
  readonly moveToComputerSessionId?: string | null;
  readonly rewindSessionId?: string | null;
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
  /** The operator sent the text in the field to every project. */
  readonly searchAllProjects?: boolean;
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

/** Entity rows the palette carries — sessions, open tabs, ready worktrees, and focused-session commands. */
export function useOsPaletteEntities({
  open,
  activeWorkspaceId,
  dataScope,
  searchAllProjects = false,
  destinationWindowId,
  destination,
  query,
  signals,
  workspaces,
}: UseOsPaletteEntitiesOptions): OsPaletteEntities {
  const locale = useLocale();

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
  const searchScope = paletteSearchScope(dataScope, remoteQuery, searchAllProjects);
  const read = useOsPaletteSessionRead({
    scope: searchScope,
    query: remoteQuery,
    worktree: worktreeFilter,
    localEnabled: sessionSearch.local,
    remoteEnabled: sessionSearch.remote,
  });
  const sessions = read.local;
  const agentLabelOf = useSessionAgentLabelOf({ enabled: open });
  const sessionRows = mergeRemotePaletteSessions(
    projectPaletteSessions(sessions.sessions, {
      agentLabelOf,
      dataScope: searchScope,
      locale,
      ownerOf: profile.aggregate ? profile.ownerOf : undefined,
      query: remoteQuery,
      workspaces,
    }),
    read.remoteSessions,
    locale
  );
  const {
    linkSessionId,
    moveSessionId,
    sameSetupSessionId,
    moveToComputerSessionId,
    rewindSessionId,
  } = usePaletteFocusedSessionCommands({
    focus,
    query,
    destination,
    signals,
    matchFocusedCommand: paletteFocusedSessionCommand,
  });
  const tabs = usePaletteTabs(open, destinationWindowId, sessions.sessions);

  const worktrees = projectPaletteWorktrees(
    dataScope,
    workspaces,
    worktreeListings,
    worktreesQuery.data,
    locale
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
  const search = paletteSessionSearchState({
    searching: sessionSearch.queried,
    pending: searchPending || sessions.paging,
    read,
    widenable:
      query.trim() !== "" && sessionSearch.local && !destination && searchScope?.kind === "project",
  });
  return {
    ...(search === undefined ? {} : { sessionSearch: search }),
    ...composePaletteSessionPage(sessionRows, rankedSessions, searchPending, sessions.paging),
    tabs: rankedTabs.rows,
    tabTotal: rankedTabs.total,
    worktrees: rankedWorktrees.rows,
    worktreeTotal: rankedWorktrees.total,
    linkSessionId,
    moveSessionId,
    sameSetupSessionId,
    moveToComputerSessionId,
    rewindSessionId,
    selectWorktree: entry =>
      applyPaletteWorktreeSelection({
        worktreeScopeId,
        activeWorkspaceId,
        entry,
      }),
  };
}

function paletteSessionSearchState({
  searching,
  pending,
  read,
  widenable,
}: {
  searching: boolean;
  /** The rows on screen answer an earlier text. */
  pending: boolean;
  read: Pick<ReturnType<typeof useOsPaletteSessionRead>, "local" | "loading" | "failed">;
  /** The field has a text, and one project was searched for it. */
  widenable: boolean;
}): OsPaletteSessionSearch | undefined {
  if (!searching) return undefined;
  return {
    settled: !pending && !read.loading && !read.failed,
    // Offered with the first answer, so that Enter on a fast query never widens it.
    canWiden: widenable && !read.local.loading,
  };
}

/** Without text there is nothing to widen: the palette reads the scope it opened on. */
function paletteSearchScope(
  dataScope: DataScope | null,
  query: string,
  searchAllProjects: boolean
): DataScope | null {
  return searchAllProjects && query !== "" && dataScope !== null ? { kind: "all" } : dataScope;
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

const noopWindowSlotSubscribe = () => () => undefined;
const closedWindowSlotVersion = () => 0;

/** Reads live tab metadata only while visible; reopening observes the current stores. */
export function usePaletteTabs(
  open: boolean,
  destinationWindowId: string | null,
  sessions: readonly SessionPayload[]
) {
  const locale = useLocale();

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
    : projectPaletteTabs(
        open,
        destinationWindowId,
        sessions,
        desktopData,
        slots,
        agentLabelOf,
        locale
      );
}

function projectPaletteTabs(
  open: boolean,
  destinationWindowId: string | null,
  sessions: readonly SessionPayload[],
  desktopData: Pick<OsDesktopRuntimeStore, "desktops" | "windows">,
  slots: ReadonlyMap<string, ReturnType<typeof windowSlotSnapshot>>,
  agentLabelOf: SessionAgentLabelOf,
  locale: Locale
): OsPaletteTabResult[] {
  const tabs: OsPaletteTabResult[] = [];
  if (open) {
    const desktopNames = new Map(desktopData.desktops.map(desktop => [desktop.id, desktop.name]));
    const sessionOf = windowSessionLookup(new Map(sessions.map(session => [session.id, session])));
    for (const win of Object.values(desktopData.windows)) {
      const app = osAppId(win.app);
      if (app === null) continue;
      if (app === "new-tab" && win.id === destinationWindowId) continue;
      const session = sessionOf(win);
      tabs.push({
        windowId: win.id,
        app,
        label: osWindowTitle(win, session, slots.get(win.id) ?? null, agentLabelOf, locale),
        desktopName: desktopNames.get(win.desktopId) ?? "",
        needsInput:
          app === "session" && session !== undefined && isNeedsYouSession(session, locale),
      });
    }
    tabs.sort((left, right) => left.label.localeCompare(right.label));
  }

  return tabs;
}
