/**
 * Interactive state controller for S11 Progress (`swarm-10-progress`):
 * single-open-series accordion (defaults to the series with the newest capture),
 * member filter, per-series capture selection, inline compare pair + divider position,
 * full-size viewer dialog, and failed-image Retry recovery with cleaned-up timers.
 */
import { useEffect, useRef, useState } from "react";

import { toast } from "@compozy/ui";

import type { SwarmCapture, SwarmCaptureSeries } from "../../model";
import type { MediaStripItemState } from "../media-strip-model";
import type { ActiveSeriesCompare } from "../progress-series-rail";

export interface ProgressCompareInit {
  readonly seriesId: string;
  readonly beforeId: string;
  readonly afterId: string;
  readonly position?: number;
}

export interface ProgressViewerInit {
  readonly seriesId: string;
  readonly captureId: string;
}

export interface UseProgressStateOptions {
  series: readonly SwarmCaptureSeries[];
  initialMemberFilter?: string | null;
  initialOpenSeriesId?: string | null;
  initialSelectedBySeries?: Readonly<Record<string, string>>;
  initialCompare?: ProgressCompareInit | null;
  initialViewer?: ProgressViewerInit | null;
}

interface ActiveCompareState extends ActiveSeriesCompare {
  readonly seriesId: string;
}

type CaptureStates = ReadonlyMap<string, MediaStripItemState>;

function newestSeriesId(series: readonly SwarmCaptureSeries[]): string | null {
  let bestId: string | null = null;
  let bestMs = -Infinity;
  for (const entry of series) {
    for (const cap of entry.captures) {
      const ms = Date.parse(cap.takenAt);
      if (Number.isFinite(ms) && ms > bestMs) {
        bestMs = ms;
        bestId = entry.id;
      }
    }
  }
  return bestId ?? series[0]?.id ?? null;
}

function defaultSelectedMap(
  series: readonly SwarmCaptureSeries[],
  overrides?: Readonly<Record<string, string>>
): Record<string, string> {
  const initial: Record<string, string> = {};
  for (const entry of series) {
    const newest = entry.captures[entry.captures.length - 1];
    if (newest) initial[entry.id] = overrides?.[entry.id] ?? newest.id;
  }
  return initial;
}

function defaultComparePair(
  series: SwarmCaptureSeries,
  selectedId: string | undefined
): { beforeId: string; afterId: string } | null {
  const { captures } = series;
  if (captures.length < 2) return null;
  const idx = captures.findIndex(cap => cap.id === selectedId);
  const safeIdx = idx >= 0 ? idx : captures.length - 1;
  if (safeIdx > 0) {
    return { beforeId: captures[safeIdx - 1]!.id, afterId: captures[safeIdx]!.id };
  }
  return { beforeId: captures[0]!.id, afterId: captures[1]!.id };
}

function initialOpenSeries(
  series: readonly SwarmCaptureSeries[],
  initialOpenSeriesId: string | null | undefined,
  initialCompare: ProgressCompareInit | null
): string | null {
  if (initialOpenSeriesId !== undefined) return initialOpenSeriesId;
  if (initialCompare) return initialCompare.seriesId;
  return newestSeriesId(series);
}

function initialCompareState(init: ProgressCompareInit | null): ActiveCompareState | null {
  if (!init) return null;
  return {
    seriesId: init.seriesId,
    beforeId: init.beforeId,
    afterId: init.afterId,
    position: init.position ?? 50,
  };
}

/** Member names in first-seen order. */
function distinctMemberNames(series: readonly SwarmCaptureSeries[]): string[] {
  return [...new Set(series.map(entry => entry.memberName))];
}

/** Keeps the open series while it is visible, else falls back to the newest visible one. */
function resolveOpenSeriesId(
  openSeriesId: string | null,
  visibleSeries: readonly SwarmCaptureSeries[]
): string | null {
  if (openSeriesId === null) return null;
  if (visibleSeries.some(entry => entry.id === openSeriesId)) return openSeriesId;
  return newestSeriesId(visibleSeries);
}

function viewerView(
  series: readonly SwarmCaptureSeries[],
  viewer: ProgressViewerInit | null,
  captureStates: CaptureStates
) {
  const viewerSeries = viewer ? (series.find(entry => entry.id === viewer.seriesId) ?? null) : null;
  const viewerIndex = viewerSeries
    ? Math.max(
        0,
        viewerSeries.captures.findIndex(cap => cap.id === viewer?.captureId)
      )
    : 0;
  const viewerCapture = viewerSeries?.captures[viewerIndex] ?? null;
  const viewerCaptureState: MediaStripItemState = viewerCapture
    ? (captureStates.get(viewerCapture.id) ?? (viewerCapture.failed ? "error" : "ready"))
    : "ready";
  return { viewerSeries, viewerIndex, viewerCaptureState };
}

function withCaptureState(
  prev: CaptureStates,
  captureId: string,
  state: MediaStripItemState
): CaptureStates {
  const next = new Map(prev);
  next.set(captureId, state);
  return next;
}

/** Failed-image Retry: a short simulated reload whose timers clear on unmount. */
function useCaptureRetry() {
  const [captureStates, setCaptureStates] = useState<CaptureStates>(() => new Map());
  const timersRef = useRef<Set<number>>(new Set());

  useEffect(() => {
    const timers = timersRef.current;
    return () => {
      for (const timerId of timers) window.clearTimeout(timerId);
      timers.clear();
    };
  }, []);

  const retryCapture = (capture: SwarmCapture) => {
    setCaptureStates(prev => withCaptureState(prev, capture.id, "loading"));
    const timerId = window.setTimeout(() => {
      timersRef.current.delete(timerId);
      setCaptureStates(prev => withCaptureState(prev, capture.id, "ready"));
      toast.message(`Reloaded capture: ${capture.caption}`);
    }, 320);
    timersRef.current.add(timerId);
  };

  return { captureStates, retryCapture };
}

export function useProgressState({
  series,
  initialMemberFilter = null,
  initialOpenSeriesId,
  initialSelectedBySeries,
  initialCompare = null,
  initialViewer = null,
}: UseProgressStateOptions) {
  const [panelOpen, setPanelOpen] = useState(true);
  const [selectedMember, setSelectedMember] = useState<string | null>(initialMemberFilter);
  const [hoveredMember, setHoveredMember] = useState<string | null>(null);
  const [openSeriesId, setOpenSeriesId] = useState<string | null>(() =>
    initialOpenSeries(series, initialOpenSeriesId, initialCompare)
  );
  const [selectedBySeries, setSelectedBySeries] = useState<Record<string, string>>(() =>
    defaultSelectedMap(series, initialSelectedBySeries)
  );
  const [compare, setCompare] = useState<ActiveCompareState | null>(() =>
    initialCompareState(initialCompare)
  );
  const [viewer, setViewer] = useState<ProgressViewerInit | null>(initialViewer);
  const { captureStates, retryCapture } = useCaptureRetry();

  const visibleSeries = selectedMember
    ? series.filter(entry => entry.memberName === selectedMember)
    : series;
  const totalCaptures = visibleSeries.reduce((sum, entry) => sum + entry.captures.length, 0);
  const effectiveOpenSeriesId = resolveOpenSeriesId(openSeriesId, visibleSeries);

  const toggleOpenSeries = (seriesId: string) => {
    if (effectiveOpenSeriesId === seriesId) {
      setOpenSeriesId(null);
      if (compare?.seriesId === seriesId) setCompare(null);
      return;
    }
    setOpenSeriesId(seriesId);
    if (compare && compare.seriesId !== seriesId) setCompare(null);
  };

  const selectCapture = (seriesId: string, captureId: string) => {
    setOpenSeriesId(seriesId);
    setSelectedBySeries(prev => ({ ...prev, [seriesId]: captureId }));
    setCompare(prev => {
      if (!prev) return null;
      if (prev.seriesId !== seriesId) return null;
      if (captureId === prev.afterId || captureId === prev.beforeId) return prev;
      return { ...prev, afterId: captureId };
    });
  };

  const toggleCompare = (seriesId: string) => {
    if (compare?.seriesId === seriesId && effectiveOpenSeriesId === seriesId) {
      setCompare(null);
      return;
    }
    const target = series.find(entry => entry.id === seriesId);
    if (!target) return;
    const pair = defaultComparePair(target, selectedBySeries[seriesId]);
    if (!pair) return;
    setOpenSeriesId(seriesId);
    setCompare({ seriesId, beforeId: pair.beforeId, afterId: pair.afterId, position: 50 });
  };

  const setComparePosition = (next: number) => {
    setCompare(prev => (prev ? { ...prev, position: next } : null));
  };

  const setCompareBefore = (captureId: string) => {
    setCompare(prev =>
      prev && captureId !== prev.afterId ? { ...prev, beforeId: captureId } : prev
    );
  };

  const setCompareAfter = (captureId: string) => {
    setCompare(prev => {
      if (!prev || captureId === prev.beforeId) return prev;
      return { ...prev, afterId: captureId };
    });
    if (compare) setSelectedBySeries(prev => ({ ...prev, [compare.seriesId]: captureId }));
  };

  const swapCompare = () => {
    setCompare(prev => (prev ? { ...prev, beforeId: prev.afterId, afterId: prev.beforeId } : null));
  };

  const closeCompare = () => setCompare(null);

  const openViewer = (seriesId: string, captureId: string) => {
    setOpenSeriesId(seriesId);
    setSelectedBySeries(prev => ({ ...prev, [seriesId]: captureId }));
    setViewer({ seriesId, captureId });
  };

  const closeViewer = () => setViewer(null);

  const selectViewerIndex = (nextIndex: number) => {
    if (!viewer) return;
    const targetSeries = series.find(entry => entry.id === viewer.seriesId);
    const targetCapture = targetSeries?.captures[nextIndex];
    if (!targetSeries || !targetCapture) return;
    setViewer({ seriesId: targetSeries.id, captureId: targetCapture.id });
    setSelectedBySeries(prev => ({ ...prev, [targetSeries.id]: targetCapture.id }));
  };

  const compareFromViewer = (targetSeries: SwarmCaptureSeries, captureIndex: number) => {
    const capture = targetSeries.captures[captureIndex];
    const pair = defaultComparePair(targetSeries, capture?.id);
    setViewer(null);
    if (!pair) return;
    setOpenSeriesId(targetSeries.id);
    setCompare({
      seriesId: targetSeries.id,
      beforeId: pair.beforeId,
      afterId: pair.afterId,
      position: 50,
    });
  };

  const { viewerSeries, viewerIndex, viewerCaptureState } = viewerView(
    series,
    viewer,
    captureStates
  );

  return {
    panelOpen,
    setPanelOpen,
    selectedMember,
    setSelectedMember,
    hoveredMember,
    setHoveredMember,
    distinctMembers: distinctMemberNames(series),
    visibleSeries,
    totalCaptures,
    openSeriesId: effectiveOpenSeriesId,
    selectedBySeries,
    compare,
    captureStates,
    viewerOpen: viewer !== null && viewerSeries !== null,
    viewerSeries,
    viewerIndex,
    viewerCaptureState,
    toggleOpenSeries,
    selectCapture,
    toggleCompare,
    setComparePosition,
    setCompareBefore,
    setCompareAfter,
    swapCompare,
    closeCompare,
    openViewer,
    closeViewer,
    selectViewerIndex,
    compareFromViewer,
    retryCapture,
  };
}
