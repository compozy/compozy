import { type Locale } from "@compozy/i18n";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ScopedComputerFailureItem } from "@/systems/computers";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope, WorkspacePayload } from "@/systems/workspace";

import type {
  ComputerSessionsSource,
  ComputerSessionsSourcesResult,
} from "../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { SessionsBoardColumnView, SessionsBoardShelf } from "../hooks/use-sessions-board";
import { buildBandLanes } from "./session-board-computer-lanes";
import {
  buildLocalFallbackBoardSource,
  emptyBoardShelf,
  evaluateMultiSourceBoardLabelGate,
  gatedBoardColumns,
  gatedBoardShelf,
  hasStatusBoardLabelConstraints,
  type BoardLabelStatusGate,
} from "./session-board-label-status";
import type { SessionLabelViewState } from "./session-labels-types";
import type { SessionRowComputerInfo } from "./session-list-computer";
import type { SessionListComputerLayout, SessionListGroupBy } from "./session-list-preferences";
import { sessionComputerOf, sessionRowKey } from "./session-row-ref";
import { resolveTogetherWorkspaceMatchState } from "./session-together-frontier";

export function scopedRemoteBoardSource(
  scope: ComputerId,
  sourcesById: ReadonlyMap<ComputerId, ComputerSessionsSource>
) {
  if (scope === "all" || !isRemoteComputerId(scope)) return null;
  return sourcesById.get(scope) ?? null;
}

export function offlineBoardLanes(
  source: ComputerSessionsSource | null,
  input: Omit<Parameters<typeof buildBandLanes>[0], "source">
) {
  return source?.read === "offline" ? buildBandLanes({ ...input, source }) : null;
}

export function addShelfProvenance(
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

export function deriveBoardScopedLabelInputs(input: {
  rawSourcesResult: ComputerSessionsSourcesResult;
  requestedScope: ComputerId;
  enabled: boolean;
  labelView: SessionLabelViewState | undefined;
}) {
  const { rawSourcesResult, requestedScope, enabled, labelView } = input;
  const hasRemoteRaw = rawSourcesResult.hasRemoteComputers;
  const effectiveScope = hasRemoteRaw ? requestedScope : "all";
  const rawSourcesById = new Map<ComputerId, ComputerSessionsSource>(
    rawSourcesResult.sources.map(source => [source.key, source])
  );
  const rawScopedRemoteSource = scopedRemoteBoardSource(effectiveScope, rawSourcesById);
  // Derive label catalogs strictly from the effective computer scope:
  // - This computer (`local`): local catalogs only (concrete or local All profiles)
  // - One remote peer: that peer's profiles only
  // - All computers (`all`): every eligible computer
  const scopedLabelMultiSources =
    !hasRemoteRaw || effectiveScope === "local"
      ? undefined
      : rawScopedRemoteSource !== null
        ? [rawScopedRemoteSource]
        : rawSourcesResult.sources;
  const labelSourcesEnabled =
    enabled && (scopedLabelMultiSources !== undefined || labelView !== undefined);
  const facetLabelView =
    enabled && hasRemoteRaw && effectiveScope !== "local" ? labelView : undefined;
  return { effectiveScope, scopedLabelMultiSources, labelSourcesEnabled, facetLabelView };
}

export function deriveBoardMultiReadMode(input: {
  sourcesResult: ComputerSessionsSourcesResult;
  effectiveScope: ComputerId;
  computersLayout: SessionListComputerLayout;
  profileAggregate: boolean;
  labelColumnsActive: boolean;
  labelView: SessionLabelViewState | undefined;
  groupBy: SessionListGroupBy;
  localLens: ProfileScopeParams;
  workspaces: readonly WorkspacePayload[];
  labelSourcesEnabled: boolean;
  multiLabelSources: SessionLabelSourcesModel;
  enabled: boolean;
}) {
  const {
    sourcesResult,
    effectiveScope,
    computersLayout,
    profileAggregate,
    labelColumnsActive,
    labelView,
    groupBy,
    localLens,
    workspaces,
    labelSourcesEnabled,
    multiLabelSources,
    enabled,
  } = input;
  const labelGroupByActive = !labelColumnsActive && Boolean(labelView?.groupBy);
  const effectiveGroupBy: SessionListGroupBy =
    labelColumnsActive || labelGroupByActive ? "none" : groupBy;
  const hasRemote = sourcesResult.hasRemoteComputers;
  const sourcesById = new Map<ComputerId, ComputerSessionsSource>(
    sourcesResult.sources.map(source => [source.key, source])
  );
  const scopedRemoteSource = scopedRemoteBoardSource(effectiveScope, sourcesById);
  const multiVisible = hasRemote && effectiveScope === "all";
  const separate = multiVisible && computersLayout === "separate";
  const together = multiVisible && computersLayout === "together";
  const hasLabelConstraints = hasStatusBoardLabelConstraints(labelView);
  const isLocalOnlyScope = !hasRemote || effectiveScope === "local";
  const multiProfileLocalActive = isLocalOnlyScope && profileAggregate && hasLabelConstraints;
  const scopedRemoteLabelBoard = scopedRemoteSource !== null && hasLabelConstraints;
  const localBoardSource =
    sourcesById.get(LOCAL_COMPUTER_ID) ??
    buildLocalFallbackBoardSource(sourcesResult.local, workspaces);
  const activeSources = scopedRemoteSource
    ? [scopedRemoteSource]
    : multiVisible
      ? sourcesResult.sources
      : multiProfileLocalActive
        ? [localBoardSource]
        : [];
  const activeLabelSources = labelSourcesEnabled ? multiLabelSources : undefined;
  const usesMultiLabelGate =
    hasLabelConstraints && (multiVisible || scopedRemoteSource !== null || multiProfileLocalActive);
  const multiLabelGate: BoardLabelStatusGate = usesMultiLabelGate
    ? evaluateMultiSourceBoardLabelGate({
        sources: activeSources,
        localLens,
        labelView,
        labelSources: activeLabelSources,
      })
    : { kind: "unconstrained" };
  const multiGateAllowsRead =
    multiLabelGate.kind === "unconstrained" || multiLabelGate.kind === "ready";
  const multiShelfEnabled =
    enabled && (multiVisible || scopedRemoteSource !== null || multiProfileLocalActive);
  const multiColumnsActive =
    enabled &&
    !labelColumnsActive &&
    !labelGroupByActive &&
    effectiveGroupBy === "none" &&
    (together || scopedRemoteLabelBoard || multiProfileLocalActive);

  return {
    labelGroupByActive,
    effectiveGroupBy,
    hasRemote,
    sourcesById,
    scopedRemoteSource,
    separate,
    together,
    isLocalOnlyScope,
    multiProfileLocalActive,
    localBoardSource,
    activeSources,
    activeLabelSources,
    multiLabelGate,
    multiGateAllowsRead,
    multiShelfEnabled,
    multiColumnsActive,
  };
}

export function buildMatchedWorkspacesMap(input: {
  isLocalOnlyScope: boolean;
  scopedRemoteSource: ComputerSessionsSource | null;
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
}): ReadonlyMap<ComputerId, readonly string[] | undefined> {
  const { isLocalOnlyScope, scopedRemoteSource, sources, scope } = input;
  if (isLocalOnlyScope) return new Map();
  const resolveMatch = (source: ComputerSessionsSource) =>
    scope?.kind === "project" && resolveTogetherWorkspaceMatchState(source, true) === "pending"
      ? undefined
      : (source.matchedWorkspaceIds ?? undefined);
  if (scopedRemoteSource) {
    return new Map([[scopedRemoteSource.key, resolveMatch(scopedRemoteSource)]]);
  }
  return new Map(sources.map(source => [source.key, resolveMatch(source)]));
}

export function resolveBoardComputersFailures(input: {
  scopedRemoteSource: ComputerSessionsSource | null;
  together: boolean;
  sources: readonly ComputerSessionsSource[];
  labelColumnsActive: boolean;
  labelGroupByActive: boolean;
  deniedSpecSets: readonly (ReadonlySet<string> | undefined)[];
  resolveTogether: (options: {
    together: boolean;
    sources: readonly ComputerSessionsSource[];
    deniedSpecSets: readonly (ReadonlySet<string> | undefined)[];
  }) => ScopedComputerFailureItem[];
}): ScopedComputerFailureItem[] {
  const {
    scopedRemoteSource,
    together,
    sources,
    labelColumnsActive,
    labelGroupByActive,
    deniedSpecSets,
    resolveTogether,
  } = input;
  if (scopedRemoteSource?.read === "denied") {
    return [
      {
        id: scopedRemoteSource.key,
        name: scopedRemoteSource.name,
        retry: scopedRemoteSource.retry,
        denied: true,
      },
    ];
  }
  return resolveTogether({
    together,
    sources,
    deniedSpecSets: !labelColumnsActive && !labelGroupByActive ? deniedSpecSets : [],
  });
}

export function resolveBoardMultiGatedViews(
  input: {
    mode: ReturnType<typeof deriveBoardMultiReadMode>;
    multiArchiveRaw: SessionsBoardShelf | undefined;
    multiLaterRaw: SessionsBoardShelf | undefined;
    togetherBoardColumns: SessionsBoardColumnView[] | null;
  },
  locale: Locale
) {
  const { mode, multiArchiveRaw, multiLaterRaw, togetherBoardColumns } = input;
  const multiArchive = mode.multiShelfEnabled
    ? mode.multiGateAllowsRead
      ? multiArchiveRaw
      : gatedBoardShelf(mode.multiLabelGate, emptyBoardShelf())
    : undefined;
  const multiLater = mode.multiShelfEnabled
    ? mode.multiGateAllowsRead
      ? multiLaterRaw
      : gatedBoardShelf(mode.multiLabelGate, emptyBoardShelf())
    : undefined;
  const togetherColumns = mode.multiColumnsActive
    ? mode.multiGateAllowsRead
      ? togetherBoardColumns
      : gatedBoardColumns(mode.multiLabelGate, [], locale)
    : null;
  return { multiArchive, multiLater, togetherColumns };
}
