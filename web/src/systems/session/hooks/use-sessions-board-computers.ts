import type { ComputerId } from "@/lib/computer-scope";
import type { ScopedComputerFailureItem } from "@/systems/computers";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import { workspaceSelectorOrAll, type DataScope, type WorkspacePayload } from "@/systems/workspace";

import type { SessionBoardColumnId, SessionBoardPayload } from "../lib/session-board-contract";
import {
  boardWorkspaceNameResolver,
  buildComputerBands,
  buildTogetherLanes,
} from "../lib/session-board-computer-lanes";
import {
  addShelfProvenance,
  buildMatchedWorkspacesMap,
  deriveBoardMultiReadMode,
  deriveBoardScopedLabelInputs,
  offlineBoardLanes,
  resolveBoardComputersFailures,
  resolveBoardMultiGatedViews,
} from "../lib/session-board-computers-helpers";
import type {
  BoardLabelStatusGate,
  SessionsBoardLabelLaneRead,
} from "../lib/session-board-label-status";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import type { SessionRowComputerInfo } from "../lib/session-list-computer";
import {
  sessionBoardSort,
  type SessionListGroupBy,
  type SessionListSort,
} from "../lib/session-list-preferences";
import type { SessionListFilters } from "../types";
import {
  useComputerSessionsSources,
  type ComputerSessionsSource,
} from "./use-computer-sessions-sources";
import { useMultiComputerLabelFacets } from "./use-multi-computer-label-facets";
import { useSessionComputerScope } from "./use-session-computer-scope";
import { sessionGroupFoldLens } from "./use-session-group-folds";
import { useSessionLabelSources, type SessionLabelSourcesModel } from "./use-session-label-sources";
import { applyDeniedLabelFacets } from "./use-session-list-computers";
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
  /** False while remote project workspaces are still pending or unmatched; prevents wide probes. */
  probeAllowed?: boolean;
  /** Per-profile translated `limit: 1` probes when a label filter is active (`#686`, `#695`). */
  labelProbeFilters?: readonly SessionListFilters[];
  /** Per-profile multi-source reader when label filters or label sort are active on an ungrouped band. */
  labelRead?: SessionsBoardLabelLaneRead;
  /** Project or profile swimlanes inside this band; `null` when the board is ungrouped. */
  lanes: SessionsBoardLane[] | null;
  /** Exact server counts for the 5 columns from `facets.board`; undefined when unknown (`K3`, `K5`). */
  boardCounts: Record<SessionBoardColumnId, number> | undefined;
  /** Resolves a card's workspace name on this computer (never raw `ws_…`, `P1`). */
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
}

export interface MultiComputerBoardModel {
  hasRemoteComputers: boolean;
  /** True only under All computers + Together layout (false in This computer, Separate, or peer-scoped). */
  together: boolean;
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
  /** Local computer source (or fallback when no remote computers are linked) for per-profile lane reads. */
  localBoardSource: ComputerSessionsSource;
  /** Combined multi-computer or local label catalogs. */
  labelSources: SessionLabelSourcesModel;
  /** True when a valid Single-select label group owns Status swimlanes (`_uiux.md` §F). */
  labelGroupByActive: boolean;
  /** True when local `All profiles` routes through per-profile board readers for active label constraints. */
  multiProfileLocalActive: boolean;
  /** Catalog readiness gate for multi-source / multi-profile Status + Later/Archive reads. */
  multiLabelGate: BoardLabelStatusGate;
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
  workspaces?: readonly WorkspacePayload[];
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
    workspaces = [],
    enabled,
  } = options;
  const order = useSessionWindowOrder();
  const sidebar = useSessionSidebarState();
  const profile = useProfileReadScope();
  const allProjects = scope?.kind === "all";
  const labelColumnsActive = labelView?.columnGroup != null;

  const rawSourcesResult = useComputerSessionsSources({
    scope,
    lens: localLens,
    shelf: "active",
    showAutomation,
    population,
    includeProfiles: true,
    includeResidents: groupBy === "project" && !labelColumnsActive,
    enabled,
    hasLabelFilter: labelView !== undefined && hasActiveLabelFilters(labelView),
  });
  const scopeState = useSessionComputerScope();
  const labelInputs = deriveBoardScopedLabelInputs({
    rawSourcesResult,
    requestedScope: scopeState.scope,
    enabled,
    labelView,
  });
  const rawLabelSources = useSessionLabelSources({
    multiSources: labelInputs.scopedLabelMultiSources,
    enabled: labelInputs.labelSourcesEnabled,
    labelView,
  });
  const sourcesResult = useMultiComputerLabelFacets({
    computerSources: rawSourcesResult,
    scope,
    localLens,
    shelf: "active",
    showAutomation,
    filterParams: population ?? {},
    labelView: labelInputs.facetLabelView,
    labelSources: rawLabelSources,
  });
  const multiLabelSources = applyDeniedLabelFacets(
    rawLabelSources,
    sourcesResult.deniedLabelFacets
  );
  const mode = deriveBoardMultiReadMode({
    sourcesResult,
    effectiveScope: labelInputs.effectiveScope,
    computersLayout: order.computers,
    profileAggregate: profile.aggregate,
    labelColumnsActive,
    labelView,
    groupBy,
    localLens,
    workspaces,
    labelSourcesEnabled: labelInputs.labelSourcesEnabled,
    multiLabelSources,
    enabled,
  });

  const multiArchiveRaw = useMultiComputerBoardShelf(
    mode.activeSources,
    scope,
    shared,
    localLens,
    "archive",
    mode.multiShelfEnabled && mode.multiGateAllowsRead,
    labelView,
    mode.activeLabelSources
  );
  const multiLaterRaw = useMultiComputerBoardShelf(
    mode.activeSources,
    scope,
    shared,
    localLens,
    "later",
    mode.multiShelfEnabled && mode.multiGateAllowsRead,
    labelView,
    mode.activeLabelSources
  );
  const togetherBoard = useTogetherBoardColumns({
    sources: mode.activeSources,
    scope,
    shared,
    localLens,
    sort: sessionBoardSort(sort),
    enabled: mode.multiColumnsActive && mode.multiGateAllowsRead,
    labelView,
    labelSources: mode.activeLabelSources,
  });
  const { multiArchive, multiLater, togetherColumns } = resolveBoardMultiGatedViews({
    mode,
    multiArchiveRaw,
    multiLaterRaw,
    togetherBoardColumns: togetherBoard.columns,
  });

  const computerBySessionId = new Map<string, SessionRowComputerInfo>(
    togetherBoard.computerBySessionId
  );
  addShelfProvenance(computerBySessionId, multiArchive, mode.sourcesById);
  addShelfProvenance(computerBySessionId, multiLater, mode.sourcesById);

  const foldLens = sessionGroupFoldLens(scope, profile, mode.effectiveGroupBy);
  const scopedOfflineLanes = offlineBoardLanes(mode.scopedRemoteSource, {
    scope,
    shared,
    sort,
    localLens,
    groupBy: mode.effectiveGroupBy,
    foldLens,
    sidebar,
    labelView,
    labelSources: mode.activeLabelSources,
  });
  const computerBands = buildComputerBands({
    enabled: mode.separate,
    sources: sourcesResult.sources,
    scope,
    shared,
    sort,
    localLens,
    groupBy: mode.effectiveGroupBy,
    foldLens,
    sidebar,
    allProjects,
    labelView,
    labelSources: mode.activeLabelSources,
  });
  const togetherLanes = buildTogetherLanes({
    enabled: mode.together && !labelColumnsActive && !mode.labelGroupByActive,
    groupBy: mode.effectiveGroupBy,
    sources: sourcesResult.sources,
    sourcesById: mode.sourcesById,
    scope,
    localLens,
    shared,
    sort,
    foldLens,
    sidebar,
    labelView,
    labelSources: mode.activeLabelSources,
  });
  const failedComputers = resolveBoardComputersFailures({
    scopedRemoteSource: mode.scopedRemoteSource,
    together: mode.together,
    sources: sourcesResult.sources,
    labelColumnsActive,
    labelGroupByActive: mode.labelGroupByActive,
    deniedSpecSets: [
      togetherBoard.deniedSpecs,
      multiArchiveRaw?.deniedSpecs,
      multiLaterRaw?.deniedSpecs,
    ],
    resolveTogether: resolveTogetherBoardFailures,
  });

  return {
    hasRemoteComputers: mode.hasRemote,
    together: mode.together,
    writableComputers: new Set(
      sourcesResult.sources.flatMap(source => (source.canOperate ? [source.key] : []))
    ),
    effectiveScope: labelInputs.effectiveScope,
    scopedRemoteSource: mode.scopedRemoteSource,
    scopedOfflineLanes,
    computerBands,
    togetherLanes,
    togetherColumns,
    computerBySessionId,
    failedComputers,
    multiArchive,
    multiLater,
    workspaceNameOf: boardWorkspaceNameResolver(sourcesResult.sources, allProjects),
    localBoardSource: mode.localBoardSource,
    labelSources: multiLabelSources,
    labelGroupByActive: mode.labelGroupByActive,
    multiProfileLocalActive: mode.multiProfileLocalActive,
    multiLabelGate: mode.multiLabelGate,
    matchedWorkspaceIdsByComputer: buildMatchedWorkspacesMap({
      isLocalOnlyScope: mode.isLocalOnlyScope,
      scopedRemoteSource: mode.scopedRemoteSource,
      sources: sourcesResult.sources,
      scope,
    }),
  };
}

export function resolveTogetherBoardFailures(options: {
  together: boolean;
  sources: readonly ComputerSessionsSource[];
  deniedSpecSets: readonly (ReadonlySet<string> | undefined)[];
}): ScopedComputerFailureItem[] {
  if (!options.together) return [];
  const deniedComputers = new Set<string>();
  for (const specs of options.deniedSpecSets) {
    if (!specs) continue;
    for (const spec of specs) {
      const sep = spec.indexOf("\u0000");
      deniedComputers.add(sep >= 0 ? spec.slice(0, sep) : spec);
    }
  }
  return options.sources.flatMap(source => {
    if (source.read === "denied" || deniedComputers.has(source.key)) {
      return [{ id: source.key, name: source.name, retry: source.retry, denied: true }];
    }
    return source.read === "failed"
      ? [{ id: source.key, name: source.name, retry: source.retry }]
      : [];
  });
}
