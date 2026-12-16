import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ScopedComputerFailureItem } from "@/systems/computers";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import { workspaceSelectorOrAll, type DataScope } from "@/systems/workspace";

import type { SessionBoardColumnId, SessionBoardPayload } from "../lib/session-board-contract";
import {
  boardWorkspaceNameResolver,
  buildBandLanes,
  buildComputerBands,
  buildTogetherLanes,
} from "../lib/session-board-computer-lanes";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import type { SessionRowComputerInfo } from "../lib/session-list-computer";
import type { SessionListGroupBy, SessionListSort } from "../lib/session-list-preferences";
import { sessionComputerOf, sessionRowKey } from "../lib/session-row-ref";
import type { SessionListFilters } from "../types";
import {
  useComputerSessionsSources,
  type ComputerSessionsSource,
} from "./use-computer-sessions-sources";
import { useSessionComputerScope } from "./use-session-computer-scope";
import { sessionGroupFoldLens } from "./use-session-group-folds";
import { useSessionLabelSources, type SessionLabelSourcesModel } from "./use-session-label-sources";
import { useSessionSidebarState } from "./use-session-sidebar-state";
import { useSessionWindowOrder } from "./use-session-window-order";
import type {
  SessionsBoardColumnView,
  SessionsBoardLane,
  SessionsBoardShelf,
} from "./use-sessions-board";
import { useMultiComputerBoardShelf } from "./use-sessions-board-multi-pages";
import { useTogetherBoardColumns } from "./use-together-board-columns";

export interface SessionsBoardComputerBand {
  source: ComputerSessionsSource;
  collapsed: boolean;
  onToggle: () => void;
  /** Filters this band's ungrouped columns read. */
  baseFilters: SessionListFilters;
  /** True when topbar focuses a project absent on this remote computer (`Opus 5`, `Astra 10`). */
  emptyRemoteMatch?: boolean;
  /** Project or profile swimlanes inside this band; `null` when the board is ungrouped. */
  lanes: SessionsBoardLane[] | null;
  /** Exact server counts for the 5 columns from `facets.board`; undefined when unknown (`K3`, `K5`). */
  boardCounts: Record<SessionBoardColumnId, number> | undefined;
  /** Resolves a card's workspace name on this computer (never raw `ws_…`, `P1`). */
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
}

export interface MultiComputerBoardModel {
  hasRemoteComputers: boolean;
  writableComputers: ReadonlySet<ComputerId>;
  /** Active effective computer scope (`"all"`, `"local"`, or a remote computer id). */
  effectiveScope: string;
  /** Non-null when scoped to a single remote computer (`F8`). */
  scopedRemoteSource: ComputerSessionsSource | null;
  scopedOfflineLanes?: SessionsBoardLane[] | null;
  /** Non-null in All computers + Separate mode (`K2`, `K3`). */
  computerBands: SessionsBoardComputerBand[] | null;
  /** Non-null in All computers + Together + Project/Profile mode (`K1`, `F6`, `Opus 3`). */
  togetherLanes: SessionsBoardLane[] | null;
  /** Non-null in All computers + Together + None mode (`Opus 4`, `Astra 9`). */
  togetherColumns: SessionsBoardColumnView[] | null;
  /** Combined provenance map for Together / multi-computer shelf cards (`K7`). */
  computerBySessionId: ReadonlyMap<string, SessionRowComputerInfo>;
  /** Failures for the compact strip (Together mode only; Separate shows them in bands, `K6`). */
  failedComputers: readonly ScopedComputerFailureItem[];
  /** Multi-computer combined Archive shelf when spanning multiple computers (`K7`). */
  multiArchive?: SessionsBoardShelf;
  /** Multi-computer combined Later shelf when spanning multiple computers (`K7`). */
  multiLater?: SessionsBoardShelf;
  /** Multi-computer project name resolver (`P1`). */
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
  /** Combined multi-computer label catalogs when remote computers are linked. */
  labelSources?: SessionLabelSourcesModel;
  /** Project-scope workspace matches per computer so label columns never widen remote scopes. */
  matchedWorkspaceIdsByComputer: ReadonlyMap<ComputerId, readonly string[] | undefined>;
}

export function boardHeaderScope(scope: DataScope | null, remote: ComputerSessionsSource | null) {
  if (!remote || scope?.kind !== "project") {
    return {
      focusedWorkspaceId: scope ? workspaceSelectorOrAll(scope) : null,
      scopedComputerId: remote?.key,
    };
  }
  const workspaces = remote.matchedWorkspaceIds ?? [];
  return {
    focusedWorkspaceId: workspaces.length === 1 ? workspaces[0]! : null,
    scopedComputerId: remote.key,
    hideAlwaysOnTop: workspaces.length !== 1,
  };
}

function addShelfProvenance(
  target: Map<string, SessionRowComputerInfo>,
  shelf: SessionsBoardShelf | undefined,
  sourcesById: ReadonlyMap<ComputerId, ComputerSessionsSource>
): void {
  if (!shelf) return;
  for (const session of shelf.sessions) {
    const computerId = sessionComputerOf(session);
    if (!isRemoteComputerId(computerId)) continue;
    const source = sourcesById.get(computerId);
    if (!source) continue;
    target.set(sessionRowKey({ computerId: source.key, sessionId: session.id }), {
      id: source.key,
      name: source.name,
      platform: source.computer.platform,
      iconKind: source.computer.iconKind,
      offline: source.read === "offline",
    });
  }
}

/**
 * Multi-computer projection for Kanban (`F13`, `K1`–`K7`):
 * - Separate: computer bands holding project/profile lanes or columns, with folded 5-column counts.
 * - Together: `project · computer` / `profile · computer` lanes, or merged columns (`Opus 3`, `Opus 4`).
 * - Scoped: one computer's board with no band header.
 */
export function useSessionsBoardComputers(options: {
  scope: DataScope | null;
  shared: SessionListFilters;
  localLens: ProfileScopeParams;
  groupBy: SessionListGroupBy;
  sort: SessionListSort;
  showAutomation: boolean;
  population?: Pick<SessionListFilters, "children" | "subagents">;
  labelView?: SessionLabelViewState;
  enabled: boolean;
}): MultiComputerBoardModel {
  const {
    scope,
    shared,
    localLens,
    groupBy,
    sort,
    showAutomation,
    population,
    labelView,
    enabled,
  } = options;
  const order = useSessionWindowOrder();
  const sidebar = useSessionSidebarState();
  const profile = useProfileReadScope();
  const allProjects = scope?.kind === "all";

  const sourcesResult = useComputerSessionsSources({
    scope,
    lens: localLens,
    shelf: "active",
    showAutomation,
    population,
    includeProfiles: true,
    includeResidents: groupBy === "project",
    enabled,
  });
  const multiLabelSources = useSessionLabelSources({
    multiSources: sourcesResult.sources,
    enabled: enabled && sourcesResult.hasRemoteComputers,
    labelView,
  });
  const scopeState = useSessionComputerScope();
  const hasRemote = sourcesResult.hasRemoteComputers;
  const effectiveScope = hasRemote ? scopeState.scope : "all";
  const sourcesById = new Map<ComputerId, ComputerSessionsSource>(
    sourcesResult.sources.map(source => [source.key, source])
  );
  const scopedRemoteSource = scopedRemoteBoardSource(effectiveScope, sourcesById);
  const multiVisible = hasRemote && effectiveScope === "all";
  const separate = multiVisible && order.computers === "separate";
  const together = multiVisible && order.computers === "together";
  const activeSources = scopedRemoteSource
    ? [scopedRemoteSource]
    : multiVisible
      ? sourcesResult.sources
      : [];
  const activeLabelSources = hasRemote ? multiLabelSources : undefined;

  const multiArchive = useMultiComputerBoardShelf(
    activeSources,
    scope,
    shared,
    localLens,
    "archive",
    enabled && (multiVisible || scopedRemoteSource !== null),
    labelView,
    activeLabelSources
  );
  const multiLater = useMultiComputerBoardShelf(
    activeSources,
    scope,
    shared,
    localLens,
    "later",
    enabled && (multiVisible || scopedRemoteSource !== null),
    labelView,
    activeLabelSources
  );
  const togetherBoard = useTogetherBoardColumns({
    sources: activeSources,
    scope,
    shared,
    localLens,
    sort,
    enabled: enabled && together && groupBy === "none",
    labelView,
    labelSources: activeLabelSources,
  });

  const computerBySessionId = new Map<string, SessionRowComputerInfo>(
    togetherBoard.computerBySessionId
  );
  addShelfProvenance(computerBySessionId, multiArchive, sourcesById);
  addShelfProvenance(computerBySessionId, multiLater, sourcesById);

  const foldLens = sessionGroupFoldLens(scope, profile, groupBy);
  const scopedOfflineLanes = offlineBoardLanes(scopedRemoteSource, {
    scope,
    shared,
    localLens,
    groupBy,
    foldLens,
    sidebar,
    labelView,
    labelSources: activeLabelSources,
  });
  const computerBands = buildComputerBands({
    enabled: separate,
    sources: sourcesResult.sources,
    scope,
    shared,
    localLens,
    groupBy,
    foldLens,
    sidebar,
    allProjects,
    labelView,
    labelSources: activeLabelSources,
  });

  const togetherLanes = buildTogetherLanes({
    enabled: together,
    groupBy,
    sources: sourcesResult.sources,
    sourcesById,
    scope,
    localLens,
    shared,
    foldLens,
    sidebar,
    labelView,
    labelSources: activeLabelSources,
  });

  const failedComputers: ScopedComputerFailureItem[] = together
    ? sourcesResult.sources.flatMap(source =>
        source.read === "failed" ? [{ id: source.key, name: source.name, retry: source.retry }] : []
      )
    : [];

  const workspaceNameOf = boardWorkspaceNameResolver(sourcesResult.sources, allProjects);

  return {
    hasRemoteComputers: hasRemote,
    writableComputers: new Set(
      sourcesResult.sources.flatMap(source => (source.canOperate ? [source.key] : []))
    ),
    effectiveScope,
    scopedRemoteSource,
    scopedOfflineLanes,
    computerBands,
    togetherLanes,
    togetherColumns: togetherBoard.columns,
    computerBySessionId,
    failedComputers,
    multiArchive,
    multiLater,
    workspaceNameOf,
    labelSources: activeLabelSources,
    matchedWorkspaceIdsByComputer: new Map(
      sourcesResult.sources.map(source => [source.key, source.matchedWorkspaceIds ?? undefined])
    ),
  };
}

function scopedRemoteBoardSource(
  scope: ComputerId,
  sourcesById: ReadonlyMap<ComputerId, ComputerSessionsSource>
) {
  if (scope === "all" || !isRemoteComputerId(scope)) return null;
  return sourcesById.get(scope) ?? null;
}

function offlineBoardLanes(
  source: ComputerSessionsSource | null,
  input: Omit<Parameters<typeof buildBandLanes>[0], "source">
) {
  return source?.read === "offline" ? buildBandLanes({ ...input, source }) : null;
}
