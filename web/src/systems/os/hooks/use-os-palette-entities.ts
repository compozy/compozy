import { useLocale } from "@compozy/i18n/react";
import { sessionWindowRouteComputer } from "../lib/session-window-identity";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { shallowEqual } from "@xstate/store";
import { useDebouncedValue } from "@/hooks/use-debounced-input";
import type { ProfileOwner } from "@/systems/profiles";
import type { SessionFindTarget, SessionSearchResultView } from "@/systems/session";
import {
  SHELL_WORKTREE_SCOPE,
  useScopedWorktreeFilter,
  useWorktreeAggregate,
  useWorktrees,
  type DataScope,
  type WorktreeNestEntry,
} from "@/systems/workspace";

import { osAppId } from "../lib/app-catalog";
import type { OsAppId, OsWindowRoute, OsDesktopRuntimeStore } from "../lib/os-types";
import { usePaletteFocusedSessionCommands } from "./use-os-palette-focused-session-commands";
import { groupWorktreeAggregate, projectPaletteWorktrees } from "../lib/palette-remote-sessions";
export { groupWorktreeAggregate };
import { applyPaletteWorktreeSelection } from "../lib/os-palette-worktree-selection";
import { useDesktop } from "./use-desktop";
import { usePaletteTabs } from "./use-os-palette-tabs";
import {
  useOsPaletteSessionResults,
  type OsPaletteSessionResults,
  type UseOsPaletteSessionResultsOptions,
} from "./use-os-palette-session-results";
import type { CmdPaletteRankSignals } from "../lib/cmd-palette-types";
import { paletteEntityQueryEnabled } from "../lib/palette-entity-query";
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
  /** The row answers an earlier text, so it does not open. */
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
  /** The content of the row when a text found the session. */
  view?: SessionSearchResultView;
  /** The message that the session opens at, with the words that Find shows. */
  find?: SessionFindTarget;
}

export interface OsPaletteEntities extends OsPaletteSessionResults {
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
  readonly workspaces: UseOsPaletteSessionResultsOptions["workspaces"];
}

function rankEntityRows<T>(
  rows: readonly T[],
  identify: (row: T) => { id: string; label: string; keywords?: readonly string[] },
  group: string,
  query: string,
  signals: CmdPaletteRankSignals | null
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
    return { rows: [], total: 0 };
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
    signals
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
  const settledQuery = useDebouncedValue(query.trim());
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
  const { localSessions, ...sessionResults } = useOsPaletteSessionResults({
    open,
    dataScope,
    destination,
    query,
    searchAllProjects,
    settledQuery,
    signals,
    workspaces,
    worktree: worktreeFilter,
  });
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
  const tabs = usePaletteTabs(open, destinationWindowId, localSessions);

  const worktrees = projectPaletteWorktrees(
    dataScope,
    workspaces,
    worktreeListings,
    worktreesQuery.data,
    locale
  );
  const rankedTabs = rankEntityRows(
    tabs,
    row => ({ id: row.windowId, label: row.label, keywords: [row.desktopName] }),
    "Tabs",
    query,
    signals
  );
  const rankedWorktrees = rankEntityRows(
    worktrees,
    row => ({ id: row.key, label: row.name, keywords: [row.branch] }),
    "Worktrees",
    query,
    signals
  );
  return {
    ...sessionResults,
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
