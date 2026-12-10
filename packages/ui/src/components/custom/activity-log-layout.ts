export type ActivityLogStatus = "done" | "running" | "attention" | "failed";

export interface ActivityLogEntry {
  id: string;
  /** Plain-language actor name (for example `"Security review"`). */
  actor?: string;
  /** Plain-language action phrase (for example `"Landed"` or `"Sent back for a fix"`). */
  action: string;
  /** Optional calm inline chip label (for example `"Writer"` or `"Endpoints"`). */
  subject?: string;
  /** Optional trailing text after the subject chip. */
  after?: string;
  /** Optional calm quote or reason shown below the main sentence. */
  quote?: string;
  /** Optional formatted clock time shown quietly on the right. */
  timeLabel?: string;
  /** Status tone of the rail dot. Defaults to `"done"`. */
  status?: ActivityLogStatus;
  /** Parallel thread identifier that forks off the main rail and merges back later. */
  thread?: string;
  /** Thread identifiers whose parallel lanes merge back into this main-rail entry. */
  merges?: readonly string[];
  /** Optional technical metadata revealed when the user clicks the row. */
  detail?: string;
}

export interface PlacedActivityRow {
  entry: ActivityLogEntry;
  index: number;
  lane: number;
  /** Side lanes curving out from main at `DOT_Y` to the bottom of the top curve band. */
  forksOut: number[];
  /** Side lanes curving in from top (`y = 0`) into main at `DOT_Y`. */
  joinsIn: number[];
  /** Side lanes entering vertically from row `i - 1` (`y = 0 -> DOT_Y`). */
  lanesAbove: number[];
  /** Side lanes exiting vertically into row `i + 1` (`DOT_Y -> bottom`, includes `forksOut` below curve band). */
  lanesBelow: number[];
  mainAbove: boolean;
  mainBelow: boolean;
}

export interface ActivityLogLayout {
  rows: PlacedActivityRow[];
  maxLane: number;
  gutterWidth: number;
}

export const ACTIVITY_RAIL_LEFT = 8;
export const ACTIVITY_LANE_STEP = 14;
export const ACTIVITY_DOT_Y = 12;
export const ACTIVITY_TOP_H = 28;

export function activityLaneX(lane: number): number {
  return ACTIVITY_RAIL_LEFT + lane * ACTIVITY_LANE_STEP;
}

/**
 * Continuous fork-and-join rail layout ported from AffectUI `agent-activity-log-clean.tsx`.
 * Entries without `thread` sit on the main rail (lane 0). A thread forks from the closest main
 * entry above its first row and joins the first later main entry that lists it in `merges`.
 * Every side lane exits row `forkIdx` cleanly via a Bezier curve, carries vertically across
 * intermediate rows, and joins back into lane 0 at `joinIdx` with zero gaps or stubs.
 */
export function layoutActivityLog(entries: readonly ActivityLogEntry[]): ActivityLogLayout {
  if (entries.length === 0) {
    return { rows: [], maxLane: 0, gutterWidth: 24 };
  }

  const threadRows = new Map<string, number[]>();
  entries.forEach((entry, idx) => {
    if (!entry.thread) return;
    const list = threadRows.get(entry.thread) ?? [];
    list.push(idx);
    threadRows.set(entry.thread, list);
  });

  const mainBefore = (idx: number): number | null => {
    for (let k = idx - 1; k >= 0; k -= 1) {
      if (!entries[k]?.thread) return k;
    }
    return null;
  };

  const mergedBy = (threadId: string, lastIdx: number): number | null => {
    for (let k = lastIdx + 1; k < entries.length; k += 1) {
      const candidate = entries[k];
      if (!candidate?.thread && candidate?.merges?.includes(threadId)) return k;
    }
    return null;
  };

  const threadMeta = new Map<
    string,
    {
      lane: number;
      forkIdx: number | null;
      firstIdx: number;
      lastIdx: number;
      joinIdx: number | null;
    }
  >();
  const busy: { lane: number; from: number; to: number }[] = [];

  for (const [threadId, rows] of threadRows.entries()) {
    const firstIdx = rows[0]!;
    const lastIdx = rows[rows.length - 1]!;
    const forkIdx = mainBefore(firstIdx);
    const joinIdx = mergedBy(threadId, lastIdx);
    const spanFrom = forkIdx ?? firstIdx;
    const spanTo = joinIdx ?? lastIdx;

    let lane = 1;
    while (busy.some(item => item.lane === lane && item.from < spanTo && spanFrom < item.to)) {
      lane += 1;
    }
    busy.push({ lane, from: spanFrom, to: spanTo });
    threadMeta.set(threadId, { lane, forkIdx, firstIdx, lastIdx, joinIdx });
  }

  let firstMain = -1;
  let lastMain = -1;
  entries.forEach((entry, idx) => {
    if (entry.thread) return;
    if (firstMain < 0) firstMain = idx;
    lastMain = idx;
  });

  let maxLane = 0;
  const rows: PlacedActivityRow[] = entries.map((entry, idx) => {
    const tMeta = entry.thread ? threadMeta.get(entry.thread) : undefined;
    const lane = tMeta ? tMeta.lane : 0;
    if (lane > maxLane) maxLane = lane;

    const forksOut: number[] = [];
    const joinsIn: number[] = [];
    const lanesAboveSet = new Set<number>();
    const lanesBelowSet = new Set<number>();

    for (const meta of threadMeta.values()) {
      const startRow = meta.forkIdx ?? meta.firstIdx;
      const endRow = meta.joinIdx ?? meta.lastIdx;

      if (meta.forkIdx === idx) {
        forksOut.push(meta.lane);
      }
      if (meta.joinIdx === idx) {
        joinsIn.push(meta.lane);
      }

      // Enters vertically at y = 0 (strictly after startRow, and before joinIdx if joining).
      if (idx > startRow && (meta.joinIdx === null ? idx <= endRow : idx < meta.joinIdx)) {
        lanesAboveSet.add(meta.lane);
      }
      // Exits vertically at bottom of row (from startRow up to the row before endRow).
      if (idx >= startRow && idx < endRow) {
        lanesBelowSet.add(meta.lane);
      }
    }

    return {
      entry,
      index: idx,
      lane,
      forksOut: forksOut.sort((a, b) => a - b),
      joinsIn: joinsIn.sort((a, b) => a - b),
      lanesAbove: [...lanesAboveSet].sort((a, b) => a - b),
      lanesBelow: [...lanesBelowSet].sort((a, b) => a - b),
      mainAbove: firstMain >= 0 && idx > firstMain && idx <= lastMain,
      mainBelow: firstMain >= 0 && idx >= firstMain && idx < lastMain,
    };
  });

  const gutterWidth = ACTIVITY_RAIL_LEFT + maxLane * ACTIVITY_LANE_STEP + 14;
  return { rows, maxLane, gutterWidth };
}
