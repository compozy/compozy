import { ChevronRight } from "@compozy/ui/icons";

import { Icon, StatusDot, cn } from "@compozy/ui";

import { useOptionalUpgradeSheetActions } from "@/systems/account";
import {
  ComputerPlatformIcon,
  ScopedComputerError,
  ScopedComputerSkeleton,
  isComputerCounted,
} from "@/systems/computers";

import { useSessionsBoardColumns } from "../../hooks/use-sessions-board";
import type { SessionsBoardComputerBand } from "../../hooks/use-sessions-board-computers";
import { useTogetherBoardColumns } from "../../hooks/use-together-board-columns";
import { useDeniedComputerSource } from "../../hooks/use-unlabeled-catalog-denial";
import {
  SESSION_BOARD_COLUMNS,
  type SessionBoardColumnId,
  type SessionBoardPayload,
} from "../../lib/session-board-contract";
import { gatedBoardColumns } from "../../lib/session-board-label-status";
import { AlwaysOnListTop } from "../always-on/always-on-list-top";
import { SessionCatalogMetadataProvider } from "../session-catalog-metadata-provider";
import { SessionListComputerStateNotice } from "../session-list/session-list-computer-note";
import { SessionsBoardColumnGlyph } from "./sessions-board-column-glyph";
import { SessionsBoardColumnsRow } from "./sessions-board-columns-row";
import { SESSIONS_BOARD_LANE_COUNT } from "./sessions-board-frame";
import { SessionsBoardSwimlane } from "./sessions-board-swimlane";
import type { SessionsBoardRow } from "./sessions-board-view";

/** Each folded column's mark, name and exact facet count stay together as the band wraps. */
function FoldedBoardBandCounts({
  boardCounts,
  needsYou,
  testIdPrefix,
}: {
  boardCounts: Record<SessionBoardColumnId, number> | undefined;
  needsYou: number;
  testIdPrefix: string;
}) {
  if (!boardCounts) return null;
  return (
    <div
      className="flex min-w-0 flex-wrap items-center gap-x-5 gap-y-1 ps-4 text-small-body text-muted-foreground @xs/band:ps-8"
      data-testid={`${testIdPrefix}-folded-counts`}
    >
      {needsYou > 0 ? (
        <StatusDot
          label={`${needsYou} need${needsYou === 1 ? "s" : ""} you`}
          size="sm"
          tone="attn"
        />
      ) : null}
      {SESSION_BOARD_COLUMNS.map(column => (
        <span className="flex items-center gap-1.5 whitespace-nowrap" key={column.id}>
          <SessionsBoardColumnGlyph id={column.id} />
          {column.label}
          <span className="text-subtle tabular-nums">{boardCounts[column.id] ?? 0}</span>
        </span>
      ))}
    </div>
  );
}

function bandColumnsConfig(band: SessionsBoardComputerBand) {
  const { labelRead, emptyRemoteMatch } = band;
  const labelGateAllowsRead =
    labelRead !== undefined &&
    (labelRead.gate.kind === "ready" || labelRead.gate.kind === "unconstrained");
  return {
    labelRead,
    labelGateAllowsRead,
    singleEnabled: !labelRead && band.source.read === "ok" && !emptyRemoteMatch,
    singleOffline: !labelRead && band.source.read === "offline" && !emptyRemoteMatch,
    togetherArgs: {
      sources: labelRead ? [labelRead.source] : [],
      scope: labelRead?.scope ?? null,
      shared: labelRead?.shared ?? band.baseFilters,
      localLens: labelRead?.localLens ?? { all_profiles: true },
      sort: labelRead?.sort ?? "created",
      enabled: Boolean(labelRead && !emptyRemoteMatch && labelGateAllowsRead),
      labelView: labelRead?.labelView,
      labelSources: labelRead?.labelSources,
    },
  };
}

function resolveBandColumns({
  band,
  labelGateAllowsRead,
  multiBandColumns,
  singleColumns,
}: {
  band: SessionsBoardComputerBand;
  labelGateAllowsRead: boolean;
  multiBandColumns: ReturnType<typeof useTogetherBoardColumns>["columns"];
  singleColumns: ReturnType<typeof useSessionsBoardColumns>;
}) {
  if (!band.labelRead) return singleColumns;
  if (band.emptyRemoteMatch) return gatedBoardColumns({ kind: "impossible" }, []);
  return labelGateAllowsRead
    ? (multiBandColumns ?? [])
    : gatedBoardColumns(band.labelRead.gate, []);
}

/** Mounted only for an open ungrouped band so folded bands never read column pages (`C7`, `K3`). */
function BandColumnsRow({
  band,
  row,
  rank,
}: {
  band: SessionsBoardComputerBand;
  row: SessionsBoardRow;
  rank: number;
}) {
  const config = bandColumnsConfig(band);
  const singleColumns = useSessionsBoardColumns(
    band.baseFilters,
    config.singleEnabled,
    band.source.key,
    config.singleOffline
  );
  const multiBand = useTogetherBoardColumns(config.togetherArgs);
  const columns = resolveBandColumns({
    band,
    labelGateAllowsRead: config.labelGateAllowsRead,
    multiBandColumns: multiBand.columns,
    singleColumns,
  });
  return (
    <SessionCatalogMetadataProvider sessions={columns.flatMap(column => column.sessions)}>
      <SessionsBoardColumnsRow
        {...row}
        columns={columns}
        layout="lane"
        regionPrefix={band.source.name}
        selectionRow={{ key: `band:${band.source.key}`, rank }}
        testIdPrefix={`sessions-board-band-${band.source.key}`}
        workspaceNameOf={band.workspaceNameOf}
      />
    </SessionCatalogMetadataProvider>
  );
}

function BandBody({
  band,
  row,
  rank,
  focusedWorkspaceId,
}: {
  band: SessionsBoardComputerBand;
  row: SessionsBoardRow;
  rank: number;
  focusedWorkspaceId?: string | null;
}) {
  const upgradeSheet = useOptionalUpgradeSheetActions();
  const { source } = band;
  const testIdPrefix = `sessions-board-band-${source.key}`;

  if (source.read === "connecting" || source.read === "failed" || source.read === "denied") {
    return (
      <div className="min-w-0 ps-4 @xs/band:ps-8">
        {source.read === "connecting" ? (
          <ScopedComputerSkeleton
            className="max-w-md"
            computerId={source.key}
            computerName={source.name}
          />
        ) : (
          <ScopedComputerError
            className="w-fit max-w-full"
            computerId={source.key}
            computerName={source.name}
            denied={source.read === "denied"}
            onRetry={source.retry}
          />
        )}
      </div>
    );
  }
  if (source.read !== "ok" && source.read !== "offline") {
    return (
      <div className="min-w-0 ps-3 @xs/band:ps-6">
        <SessionListComputerStateNotice
          computerId={source.key}
          name={source.name}
          onRetry={source.retry}
          onUpgrade={upgradeSheet ? () => upgradeSheet.openUpgradeSheet() : undefined}
          read={source.read}
          testIdPrefix={testIdPrefix}
        />
      </div>
    );
  }
  const localStrip = source.isLocal ? (
    <AlwaysOnListTop
      currentSessionId={row.currentSessionId}
      groupBy="none"
      onOpenSession={session => row.onOpen(session as SessionBoardPayload)}
      surface="ring-canvas"
      workspaceId={focusedWorkspaceId ?? null}
    />
  ) : null;

  if (
    source.read === "ok" &&
    source.count === 0 &&
    !band.lanes?.some(lane => lane.group.hasResident)
  ) {
    return (
      <div className="min-w-0 ps-3 @xs/band:ps-6">
        {localStrip}
        <p className="m-0 text-small-body wrap-anywhere text-muted-foreground rtl:text-right rtl:[unicode-bidi:plaintext]">
          No sessions on {source.name} yet.
        </p>
      </div>
    );
  }

  const dim = source.read === "offline" ? "opacity-70" : undefined;
  if (band.lanes !== null) {
    return (
      <div className={cn("flex min-w-0 flex-col gap-1 ps-3 @xs/band:ps-6", dim)}>
        {band.lanes.map((lane, index) => (
          <SessionsBoardSwimlane
            {...row}
            key={lane.group.key}
            lane={lane}
            selectionRow={{
              key: `band:${source.key}:lane:${lane.group.key}`,
              rank: rank * 100 + index,
            }}
            workspaceNameOf={band.workspaceNameOf}
          />
        ))}
      </div>
    );
  }
  return (
    <div className={cn("flex min-w-0 flex-col gap-2 ps-3 @xs/band:ps-6", dim)}>
      {localStrip}
      <BandColumnsRow band={band} rank={rank} row={row} />
    </div>
  );
}

/** One computer band on the Separate Kanban board (`F13`, `K2`, `K3`, `K5`, `K6`). */
export function SessionsBoardComputerBandView({
  band,
  row,
  rank,
  focusedWorkspaceId,
}: {
  band: SessionsBoardComputerBand;
  row: SessionsBoardRow;
  rank: number;
  focusedWorkspaceId?: string | null;
}) {
  const source = useDeniedComputerSource(
    band.source,
    { ...band.baseFilters, limit: 1 },
    {
      probeAllowed: band.probeAllowed ?? !band.emptyRemoteMatch,
      emptyRemoteMatch: band.emptyRemoteMatch === true,
      probeFiltersList: band.labelProbeFilters,
    }
  );
  const effectiveBand = source === band.source ? band : { ...band, source, boardCounts: undefined };
  const { collapsed, onToggle } = effectiveBand;
  const counted = isComputerCounted(source.read);
  const testId = `sessions-board-band-${source.key}`;

  // Contain intrinsic width so only the columns extend the board's horizontal scroll range.
  return (
    <section
      aria-label={source.name}
      className="@container/band flex min-w-0 flex-col gap-2 border-t border-line-soft pt-3 first:border-t-0 first:pt-0"
      data-collapsed={collapsed ? "true" : undefined}
      data-testid={testId}
    >
      <button
        aria-expanded={!collapsed}
        className="flex min-h-8 w-fit max-w-full items-center gap-2 rounded-sm px-1 py-1 text-start hover:bg-surface-2 focus-visible:shadow-focus-ring focus-visible:outline-none"
        data-testid={`${testId}-header`}
        onClick={onToggle}
        type="button"
      >
        <Icon
          as={ChevronRight}
          className={cn(
            "shrink-0 text-faint app-motion-safe:transition-transform app-motion-safe:duration-fast app-motion-safe:ease-out",
            collapsed ? "rtl:rotate-180" : "rotate-90"
          )}
          size="sm"
        />
        <ComputerPlatformIcon
          className="size-4 shrink-0"
          iconKind={source.computer.iconKind}
          platform={source.computer.platform}
          size="sm"
          tone="muted"
        />
        <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
          <bdi className="min-w-0 text-item-title font-medium wrap-anywhere text-fg">
            {source.name}
          </bdi>
          <bdi
            className={cn(
              "min-w-0 text-eyebrow wrap-anywhere",
              source.read === "incompatible" || source.read === "denied"
                ? "text-warning"
                : source.read === "offline" || source.read === "offline_empty"
                  ? "text-faint"
                  : "text-subtle"
            )}
          >
            {source.detail}
          </bdi>
        </span>
        {counted && source.count !== null ? (
          <span className={SESSIONS_BOARD_LANE_COUNT} data-testid={`${testId}-count`}>
            {source.count}
          </span>
        ) : null}
      </button>
      {collapsed ? (
        counted ? (
          <FoldedBoardBandCounts
            boardCounts={effectiveBand.boardCounts}
            needsYou={source.needsYou}
            testIdPrefix={testId}
          />
        ) : null
      ) : (
        <BandBody
          band={effectiveBand}
          focusedWorkspaceId={focusedWorkspaceId}
          rank={rank}
          row={row}
        />
      )}
    </section>
  );
}
