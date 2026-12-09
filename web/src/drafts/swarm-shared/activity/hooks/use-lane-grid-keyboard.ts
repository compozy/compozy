/**
 * Roving keyboard grid for the Activity lane chart (ported from AffectUI `critical-path-clean.tsx`).
 * One tab stop for the entire chart: Left/Right walk along a lane, Home/End jump to lane ends,
 * Up/Down hop across lanes to the temporally closest block, Enter/Space opens a block popover,
 * and Escape closes the popover and returns focus to its trigger block.
 */
import { useRef, useState, type KeyboardEvent } from "react";

import type { LaneRowModel, VisibleLaneSpan } from "../activity-model";

export interface LaneGridKeyboardState {
  activeBlockId: string | null;
  openBlockId: string | null;
  registerBlockEl: (id: string, el: HTMLButtonElement | null) => void;
  setOpenBlockId: (id: string | null) => void;
  handleBlockKeyDown: (event: KeyboardEvent<HTMLButtonElement>, span: VisibleLaneSpan) => void;
  handleBlockFocus: (id: string) => void;
}

function findClosestAcrossLane(
  rows: readonly LaneRowModel[],
  laneIndex: number,
  targetMidMs: number,
  direction: -1 | 1
): VisibleLaneSpan | undefined {
  for (let i = laneIndex + direction; i >= 0 && i < rows.length; i += direction) {
    const rowSpans = rows[i]?.spans;
    if (!rowSpans || rowSpans.length === 0) continue;
    let best = rowSpans[0]!;
    let bestDist = Math.abs((best.fromMs + best.toMs) / 2 - targetMidMs);
    for (let j = 1; j < rowSpans.length; j += 1) {
      const candidate = rowSpans[j]!;
      const dist = Math.abs((candidate.fromMs + candidate.toMs) / 2 - targetMidMs);
      if (dist < bestDist) {
        best = candidate;
        bestDist = dist;
      }
    }
    return best;
  }
  return undefined;
}

export function useLaneGridKeyboard(rows: readonly LaneRowModel[]): LaneGridKeyboardState {
  const [activeId, setActiveId] = useState<string | null>(null);
  const [openBlockId, setOpenBlockId] = useState<string | null>(null);
  const blockEls = useRef(new Map<string, HTMLButtonElement>());

  const allSpans: VisibleLaneSpan[] = [];
  const laneIndexById = new Map<string, number>();
  rows.forEach((row, index) => {
    laneIndexById.set(row.id, index);
    for (const span of row.spans) allSpans.push(span);
  });

  const validActive =
    activeId && allSpans.some(span => span.id === activeId)
      ? activeId
      : (allSpans[0]?.id ?? null);

  const registerBlockEl = (id: string, el: HTMLButtonElement | null) => {
    if (el) blockEls.current.set(id, el);
    else blockEls.current.delete(id);
  };

  const focusBlock = (span?: VisibleLaneSpan) => {
    if (!span) return;
    setActiveId(span.id);
    blockEls.current.get(span.id)?.focus();
  };

  const handleBlockKeyDown = (event: KeyboardEvent<HTMLButtonElement>, span: VisibleLaneSpan) => {
    const laneIdx = laneIndexById.get(span.laneId) ?? 0;
    const laneSpans = rows[laneIdx]?.spans ?? [];
    const spanIdx = laneSpans.findIndex(item => item.id === span.id);
    const midMs = (span.fromMs + span.toMs) / 2;

    if (event.key === "ArrowLeft") {
      event.preventDefault();
      focusBlock(laneSpans[spanIdx - 1]);
    } else if (event.key === "ArrowRight") {
      event.preventDefault();
      focusBlock(laneSpans[spanIdx + 1]);
    } else if (event.key === "Home") {
      event.preventDefault();
      focusBlock(laneSpans[0]);
    } else if (event.key === "End") {
      event.preventDefault();
      focusBlock(laneSpans.at(-1));
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      focusBlock(findClosestAcrossLane(rows, laneIdx, midMs, -1));
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      focusBlock(findClosestAcrossLane(rows, laneIdx, midMs, 1));
    } else if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      setActiveId(span.id);
      setOpenBlockId(prev => (prev === span.id ? null : span.id));
    } else if (event.key === "Escape" && openBlockId) {
      event.preventDefault();
      event.stopPropagation();
      const targetId = openBlockId;
      setOpenBlockId(null);
      blockEls.current.get(targetId)?.focus();
    }
  };

  const handleBlockFocus = (id: string) => {
    setActiveId(id);
  };

  return {
    activeBlockId: validActive,
    openBlockId,
    registerBlockEl,
    setOpenBlockId,
    handleBlockKeyDown,
    handleBlockFocus,
  };
}
