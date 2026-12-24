import { type KeyboardEvent, useRef, useState } from "react";

import { useMeasure } from "../../../../hooks/use-measure";
import { useInitialState } from "../../../use-initial-state";
import { traceAxis } from "../trace-axis-model";
import {
  buildTraceTree,
  closedAtFirst,
  lastMoment,
  longestLeaf,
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
  const [toggled, setToggled] = useState<Readonly<Record<string, boolean>>>({});
  const [activeId, setActiveId] = useState<string | null>(null);
  const [details, setDetails] = useState<OpenDetails | null>(null);
  const [trackRef, track] = useMeasure<HTMLDivElement>();
  const lineElements = useRef(new Map<string, HTMLElement>());

  const filter = controlledFilter ?? innerFilter;
  const tree = buildTraceTree({ rows, root, filter, start, now });
  const closed = closedAtFirst(tree, filter);
  const lines = traceLines(tree, id => toggled[id] ?? !closed.has(id));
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

  const handleKeyDown = (event: KeyboardEvent<HTMLElement>, line: TraceLine) => {
    if (event.target !== event.currentTarget) return;
    const index = lines.findIndex(item => item.node.id === line.node.id);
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
      Enter: () => toggleDetails(line, event.currentTarget),
      " ": () => toggleDetails(line, event.currentTarget),
      Escape: () => setDetails(null),
    };
    const move = moves[event.key];
    if (!move) return;
    event.preventDefault();
    move();
  };

  const registerLine = (id: string) => (element: HTMLElement | null) => {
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
    counts: traceCounts(rows),
    lines,
    longest: longestLeaf(tree, now),
    axis: traceAxis(start, Math.max(lastMoment(tree, now), start), track.width),
    trackRef,
    trackWidth: track.width,
    tabStop,
    details: details && detailsNode ? { anchor: details.anchor, node: detailsNode } : null,
    closeDetails: () => setDetails(null),
    dismissDetails,
    toggleDetails,
    toggleLine,
    registerLine,
    handleKeyDown,
  };
}

export type TraceWaterfallState = ReturnType<typeof useTraceWaterfall>;
