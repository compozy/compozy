import { type KeyboardEvent, useRef, useState } from "react";

import { useMeasure } from "../../../../hooks/use-measure";
import { hasKeyModifier } from "../../../../lib/key-modifier";
import { useInitialState } from "../../../use-initial-state";
import { traceAxis, traceRange } from "../trace-axis-model";
import {
  buildTraceTree,
  closedAtFirst,
  lastMoment,
  longestLeaf,
  reachesNow,
  settledTraceNow,
  traceCounts,
  traceLines,
  type TraceLine,
  type TraceNode,
  type TraceRoot,
} from "../trace-model";
import type { TraceFilter, TraceRow } from "../trace-types";

export interface UseTraceWaterfallOptions {
  rows: readonly TraceRow[];
  root?: TraceRoot;
  start: number;
  now: number;
  filter?: TraceFilter;
  defaultFilter: TraceFilter;
  onFilterChange?: (filter: TraceFilter) => void;
}

interface TraceLinesInput {
  rows: readonly TraceRow[];
  root?: TraceRoot;
  start: number;
  filter: TraceFilter;
  /** Last change of the tree. It stays the same between two changes. */
  settled: number;
}

/**
 * The tree and its open lines. A move of the clock changes neither, and a hook of their own lets the
 * compiler keep each result.
 */
function useTraceLines({ rows, root, start, filter, settled }: TraceLinesInput) {
  const [toggled, setToggled] = useState<Readonly<Record<string, boolean>>>({});
  const tree = buildTraceTree({ rows, root, filter, start, now: settled });
  const closed = closedAtFirst(tree, filter);
  return {
    tree,
    lines: traceLines(tree, id => toggled[id] ?? !closed.has(id)),
    longest: longestLeaf(tree, settled),
    counts: traceCounts(rows),
    /** Last known start or end. */
    known: Math.max(start, lastMoment(tree)),
    /** A bar grows with the clock. */
    grows: tree.some(reachesNow),
    setToggled,
  };
}

/** The measured axis. It takes the range and not the clock, so it stays the same between two steps. */
function useTraceAxis(start: number, range: number) {
  const [trackRef, track] = useMeasure<HTMLDivElement>();
  return { trackRef, trackWidth: track.width, axis: traceAxis(start, range, track.width) };
}

interface OpenDetails {
  id: string;
  anchor: HTMLElement;
}

function barOf(line: HTMLElement): HTMLElement {
  return line.querySelector<HTMLElement>("[data-trace-bar]") ?? line;
}

function findNode(nodes: readonly TraceNode[], id: string): TraceNode | undefined {
  for (const node of nodes) {
    const found = node.id === id ? node : findNode(node.children, id);
    if (found) return found;
  }
  return undefined;
}

function insideLine(target: EventTarget | null | undefined): boolean {
  return target instanceof Element && target.closest("[data-trace-line]") !== null;
}

/** Filter, open lines, keyboard focus and details of the waterfall. */
export function useTraceWaterfall({
  rows,
  root,
  start,
  now,
  filter: controlledFilter,
  defaultFilter,
  onFilterChange,
}: UseTraceWaterfallOptions) {
  const [innerFilter, setInnerFilter] = useInitialState(defaultFilter);
  const [activeId, setActiveId] = useState<string | null>(null);
  const [details, setDetails] = useState<OpenDetails | null>(null);
  const lineElements = useRef(new Map<string, HTMLElement>());

  const filter = controlledFilter ?? innerFilter;
  // The tree and the axis change in steps. Only the open bars and the clock line follow each `now`.
  const settled = settledTraceNow(rows, now);
  const { tree, lines, longest, counts, known, grows, setToggled } = useTraceLines({
    rows,
    root,
    start,
    filter,
    settled,
  });
  const latest = grows ? Math.max(known, now) : known;
  const measured = useTraceAxis(start, traceRange(start, latest));
  const tabStop = lines.some(line => line.node.id === activeId) ? activeId : lines[0]?.node.id;

  const changeFilter = (next: TraceFilter) => {
    setInnerFilter(next);
    setToggled({});
    setDetails(null);
    onFilterChange?.(next);
  };
  const setOpen = (id: string, open: boolean) => setToggled(prev => ({ ...prev, [id]: open }));
  const toggleLine = (line: TraceLine) => {
    setActiveId(line.node.id);
    setOpen(line.node.id, !line.open);
  };
  const focusLine = (id: string | null | undefined) => {
    if (!id) return;
    setActiveId(id);
    lineElements.current.get(id)?.focus();
  };
  const toggleDetails = (line: TraceLine, element: HTMLElement) => {
    setActiveId(line.node.id);
    if (line.node.kind === "note") return;
    setDetails(prev =>
      prev?.id === line.node.id ? null : { id: line.node.id, anchor: barOf(element) }
    );
  };

  // One listener on the tree serves every line, so a new line does not change the others.
  const handleKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    const { target } = event;
    if (!(target instanceof HTMLElement) || hasKeyModifier(event)) return;
    const index = lines.findIndex(item => item.node.id === target.dataset.traceLine);
    const line = lines[index];
    if (!line) return;
    const parent = line.node.children.length > 0;
    const moves: Record<string, () => void> = {
      ArrowDown: () => focusLine(lines[index + 1]?.node.id),
      ArrowUp: () => focusLine(lines[index - 1]?.node.id),
      Home: () => focusLine(lines[0]?.node.id),
      End: () => focusLine(lines.at(-1)?.node.id),
      ArrowRight: () => {
        if (!parent) return;
        if (line.open) focusLine(lines[index + 1]?.node.id);
        else setOpen(line.node.id, true);
      },
      ArrowLeft: () => {
        if (line.open) setOpen(line.node.id, false);
        else focusLine(line.parentId);
      },
      Enter: () => toggleDetails(line, target),
      " ": () => toggleDetails(line, target),
      Escape: () => setDetails(null),
    };
    const move = moves[event.key];
    if (!move) return;
    event.preventDefault();
    move();
  };

  const registerLine = (id: string, element: HTMLElement | null) => {
    if (element) lineElements.current.set(id, element);
    else lineElements.current.delete(id);
  };

  // A press on a line belongs to that line: it moves or closes the details itself.
  const dismissDetails = (event: Event) => {
    const next = event instanceof FocusEvent ? event.relatedTarget : null;
    if (event.type !== "keydown" && (insideLine(event.target) || insideLine(next))) return;
    setDetails(null);
  };
  const detailsNode = details ? findNode(tree, details.id) : undefined;

  return {
    filter,
    changeFilter,
    counts,
    lines,
    longest,
    ...measured,
    tabStop,
    details: details && detailsNode ? { anchor: details.anchor, node: detailsNode } : null,
    closeDetails: () => setDetails(null),
    dismissDetails,
    toggleDetails,
    toggleLine,
    registerLine,
    treeProps: { onKeyDown: handleKeyDown },
  };
}

export type TraceWaterfallState = ReturnType<typeof useTraceWaterfall>;
