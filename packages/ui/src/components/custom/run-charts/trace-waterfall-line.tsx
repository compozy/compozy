import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { memo } from "react";

import { ChevronDown, TriangleAlert } from "../../../icons";
import { cn } from "../../../lib/utils";
import { Spinner } from "../../spinner";
import { axisPercent, type TraceAxis, type TraceTagSide } from "./trace-axis-model";
import type { TraceLineTag } from "./trace-line-tag";
import { TraceMark } from "./trace-icons";
import { reachesNow, sameLine, spanEnd, type TraceLine, type TraceNode } from "./trace-model";
import { hasOpenEdge, paintVars, tracePaint } from "./trace-paint";
import { nodeKindText, nodeName, TRACE_STATE_TEXT } from "./trace-texts";

const MAX_INDENT = 8;
const INDENT_PX = 14;
/** Same color as the bar, but solid, so the child marks stay behind the length. */
const TAG_ON_MARKS =
  "[background:linear-gradient(var(--trace-fill),var(--trace-fill)),var(--color-card)]";
/** A folded line draws at most this number of child marks. */
const MAX_MARKS = 240;

const TAG_INK: Record<TraceTagSide, string> = {
  after: "bg-card",
  inside: "flex-row-reverse text-fg",
  before: "flex-row-reverse bg-card",
};

export interface TraceWaterfallLineProps extends TraceLineTag {
  line: TraceLine;
  axis: TraceAxis;
  locale: Locale;
  longest: boolean;
  selected: boolean;
  tabStop: boolean;
  registerLine: (id: string, element: HTMLElement | null) => void;
  onToggle: (line: TraceLine) => void;
  onSelect: (line: TraceLine, element: HTMLElement) => void;
}

/** Right edge of a bar. The waterfall sets the variable, so a frame of the clock changes one element. */
function endPercent(axis: TraceAxis, node: TraceNode): string {
  return reachesNow(node) ? "var(--trace-now)" : `${axisPercent(axis, spanEnd(node, node.start))}%`;
}

function barBox(axis: TraceAxis, node: TraceNode, min: number) {
  const left = `${axisPercent(axis, node.start)}%`;
  return { left, width: `max(${min}px, calc(${endPercent(axis, node)} - ${left}))` };
}

function LongestChip({ locale }: { locale: Locale }) {
  return (
    <span className="shrink-0 rounded-xs bg-attn-tint px-1.5 text-micro leading-4 font-medium text-attn @max-[400px]/trace:size-1.5 @max-[400px]/trace:overflow-hidden @max-[400px]/trace:rounded-pill @max-[400px]/trace:bg-attn @max-[400px]/trace:p-0 @max-[400px]/trace:text-transparent">
      {m.ui_trace_charts_longest({}, { locale })}
    </span>
  );
}

function LineName({
  line,
  locale,
  length,
  longest,
  onToggle,
}: Pick<TraceWaterfallLineProps, "line" | "locale" | "length" | "longest" | "onToggle">) {
  const { node, depth, open, hidden } = line;
  const parent = node.children.length > 0;
  return (
    <span
      className={cn(
        "flex h-7.5 min-w-0 items-center @max-[560px]/trace:h-7",
        node.kind === "note" && "col-span-full"
      )}
    >
      <span
        aria-hidden="true"
        className="shrink-0 self-stretch bg-[repeating-linear-gradient(90deg,transparent_0_7.75px,var(--color-line)_7.75px_8.25px,transparent_8.25px_14px)]"
        style={{ width: Math.min(depth, MAX_INDENT) * INDENT_PX }}
      />
      {parent ? (
        <button
          aria-hidden="true"
          className="mr-1 grid h-5 w-4 shrink-0 place-items-center rounded-xs text-muted-foreground transition-colors duration-fast ease-out hover:bg-surface-2 hover:text-fg pointer-coarse:-ml-1 pointer-coarse:h-7 pointer-coarse:w-6"
          onClick={event => {
            event.stopPropagation();
            onToggle(line);
          }}
          tabIndex={-1}
          type="button"
        >
          <ChevronDown
            className={cn(
              "size-3 transition-transform duration-base ease-out",
              !open && "-rotate-90"
            )}
          />
        </button>
      ) : (
        <span aria-hidden="true" className="mr-1 w-4 shrink-0" />
      )}
      {node.kind === "note" ? null : (
        <span className="mr-2 grid size-5 shrink-0 place-items-center overflow-hidden rounded-xs bg-card text-fg-2 shadow-card">
          <TraceMark node={node} />
        </span>
      )}
      {/* A detail without room for a few letters wraps to the second row, which the fixed height hides. */}
      <span className="flex h-[1lh] min-w-0 flex-1 flex-wrap items-baseline gap-x-1.5 overflow-hidden text-small-body whitespace-nowrap">
        <span
          className={cn(
            "max-w-full shrink-0 truncate text-fg",
            parent && "font-medium text-fg-strong",
            node.kind === "note" && "bg-card pr-2 text-muted-foreground"
          )}
          dir="auto"
        >
          {nodeName(node, locale)}
        </span>
        {node.detail ? (
          <span
            className="min-w-0 flex-1 basis-10 truncate text-meta leading-small-body text-muted-foreground @max-[360px]/trace:hidden"
            dir="auto"
          >
            {node.detail}
          </span>
        ) : null}
      </span>
      {hidden > 0 ? (
        <span className="ml-1.5 shrink-0 rounded-xs bg-surface-2 px-1.5 text-micro leading-4.5 font-medium text-fg-2 tabular-nums">
          +{hidden}
        </span>
      ) : null}
      {node.state === "running" && !parent ? (
        <Spinner aria-hidden="true" className="ml-1 size-3 shrink-0 text-brand" />
      ) : null}
      {node.state === "failed" ? (
        <TriangleAlert aria-hidden="true" className="ml-1 size-3 shrink-0 text-destructive" />
      ) : null}
      {length ? (
        <span
          className={cn(
            "ml-2 hidden shrink-0 items-center gap-1.5 text-meta text-fg-2 tabular-nums @max-[560px]/trace:flex",
            node.state === "failed" && "text-destructive"
          )}
        >
          {longest ? <LongestChip locale={locale} /> : null}
          {length}
        </span>
      ) : null}
    </span>
  );
}

/** The calls of a folded line, as thin marks on its bar. */
function FoldedMarks({ line, axis }: Pick<TraceWaterfallLineProps, "line" | "axis">) {
  return (
    <>
      {line.node.children.slice(0, MAX_MARKS).map(child => (
        <span
          className={cn(
            "absolute top-1/2 h-1.25 -translate-y-1/2 rounded-[1.5px] opacity-90",
            !reachesNow(child) && "transition-[left,width] duration-slow ease-out"
          )}
          key={child.id}
          style={{
            ...barBox(axis, child, 2),
            background: tracePaint(child).mark,
          }}
        />
      ))}
    </>
  );
}

/** The length of the line, beside its bar or on it. */
function LineLength({ line, axis, locale, length, side, longest, selected }: LineBarProps) {
  const { node, open } = line;
  const folded = node.children.length > 0 && !open;
  const from = `${axisPercent(axis, node.start)}%`;
  const to = endPercent(axis, node);
  return (
    <span
      className={cn(
        "absolute top-1/2 flex h-4.5 -translate-y-1/2 items-center gap-1.5 rounded-xxs px-1 text-meta whitespace-nowrap text-fg-2 tabular-nums @max-[560px]/trace:hidden",
        !reachesNow(node) && "transition-[left,right] duration-slow ease-out",
        TAG_INK[side],
        node.state === "failed" && "text-destructive",
        folded && side === "inside" && TAG_ON_MARKS,
        selected && side !== "inside" && "bg-transparent"
      )}
      style={
        side === "after"
          ? { left: `calc(max(${to}, ${from} + 3px) + 2px)` }
          : { right: `calc(100% - ${side === "inside" ? to : from} + 2px)` }
      }
    >
      {length}
      {longest ? <LongestChip locale={locale} /> : null}
    </span>
  );
}

type LineBarProps = Pick<
  TraceWaterfallLineProps,
  "line" | "axis" | "length" | "side" | "locale" | "longest" | "selected"
>;

function LineBar(bar: LineBarProps) {
  const { line, axis, length, selected } = bar;
  const { node, open } = line;
  const folded = node.children.length > 0 && !open;
  const running = node.state === "running";
  return (
    <span className="relative block h-7.5 min-w-0 @max-[560px]/trace:h-3">
      <span
        className={cn(
          "absolute top-1/2 h-3.5 -translate-y-1/2 overflow-hidden rounded-xxs border-[0.5px] border-[var(--trace-edge)] [background:var(--trace-fill)] duration-slow ease-out @max-[560px]/trace:h-2.5",
          // A bar that grows follows the clock line without a delay.
          reachesNow(node)
            ? "transition-[opacity,border-color]"
            : "transition-[left,width,opacity,border-color]",
          "group-hover/line:border-[var(--trace-mark)]",
          selected && "border-[var(--trace-mark)]",
          hasOpenEdge(node) && "border border-dashed",
          folded && "opacity-75",
          running && "progress-glint after:opacity-45"
        )}
        data-trace-bar=""
        style={barBox(axis, node, 3)}
      >
        {running ? (
          <span className="absolute inset-y-0 right-0 w-7 max-w-full bg-linear-to-r from-transparent to-[var(--trace-edge)]" />
        ) : null}
      </span>
      {folded ? <FoldedMarks axis={axis} line={line} /> : null}
      {length ? <LineLength {...bar} /> : null}
    </span>
  );
}

/** A new call gives a new tree, and most of its lines draw the same as before. */
function sameProps(
  { line, ...before }: TraceWaterfallLineProps,
  { line: nextLine, ...next }: TraceWaterfallLineProps
): boolean {
  const keys = Object.keys(next) as (keyof typeof next)[];
  return sameLine(line, nextLine) && keys.every(key => before[key] === next[key]);
}

/**
 * One line of the waterfall: its place in the tree at the left, its time at the right. The clock runs
 * through the list, and the compiler does not skip the items of a list, so `memo` does it.
 */
export const TraceWaterfallLine = memo(function TraceWaterfallLine({
  line,
  axis,
  length,
  side,
  locale,
  longest,
  selected,
  tabStop,
  registerLine,
  onToggle,
  onSelect,
}: TraceWaterfallLineProps) {
  const { node, depth, open } = line;
  const note = node.kind === "note";
  const state = TRACE_STATE_TEXT[node.state]({}, { locale });
  const label = note
    ? nodeName(node, locale)
    : [nodeName(node, locale), nodeKindText(node, locale), state, length]
        .filter((part, index, parts) => part && parts.indexOf(part) === index)
        .join(", ");
  return (
    <div
      aria-expanded={node.children.length > 0 ? open : undefined}
      aria-label={label}
      aria-level={depth + 1}
      aria-selected={selected}
      className={cn(
        "group/line grid h-7.5 grid-cols-[14.5rem_minmax(0,1fr)] gap-x-3.5 pr-4 pl-2.5 outline-none",
        "transition-colors duration-fast ease-out focus-visible:shadow-focus-inset",
        "@max-[560px]/trace:h-11.5 @max-[560px]/trace:grid-cols-[minmax(0,1fr)] @max-[560px]/trace:grid-rows-[1.75rem_0.75rem] @max-[560px]/trace:pr-3",
        "animate-in duration-base fade-in-0",
        note ? "@max-[560px]/trace:h-7" : "cursor-pointer hover:bg-surface-2/50",
        selected && "bg-surface-2"
      )}
      data-kind={node.kind}
      data-row-id={node.target.rowId}
      data-state={node.state}
      data-trace-line={node.id}
      onClick={event => onSelect(line, event.currentTarget)}
      ref={element => registerLine(node.id, element)}
      role="treeitem"
      style={paintVars(tracePaint(node))}
      tabIndex={tabStop ? 0 : -1}
      title={node.error}
    >
      <LineName length={length} line={line} locale={locale} longest={longest} onToggle={onToggle} />
      {note ? null : (
        <LineBar
          axis={axis}
          length={length}
          line={line}
          locale={locale}
          longest={longest}
          selected={selected}
          side={side}
        />
      )}
    </div>
  );
}, sameProps);
