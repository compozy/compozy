import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState } from "react";
import type { ComponentProps } from "react";
import { ChevronRight } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import { Button, SkeletonText, StateGlyph, cn } from "@compozy/ui";

import {
  type LoopChildRunRead as LoopChildRunReadState,
  useLoopChildRun,
  useLoopChildRunInputs,
} from "../../hooks/use-loop-child-run";
import { type LoopChildRunInputs, childRunInputLabels } from "../../lib/loop-run-child-inputs";
import { type LoopStepChildRun, childRunsToggleLabel } from "../../lib/loop-run-child-runs";
import { humanizeLoopNodeId } from "../../lib/loop-node-labels";
import { LoopStatusMark } from "../loop-status-mark";
import { useLoopRunChildRead } from "../../hooks/use-loop-run-child-read";
import { useWindowBindingSearch } from "@/systems/workspace";

/** Rows read before the list asks; each open row keeps three reads polling. */
const CHILD_RUNS_VISIBLE_LIMIT = 8;
/**
 * How deep a nested loop opens in place. Past it, the child's own page is one
 * click away; a tree drawn any deeper stops fitting the step it hangs from.
 */
const CHILD_RUNS_MAX_DEPTH = 3;

/** The child's run status, or a placeholder while its detail is still arriving. */
function LoopRunChildRunStatus({ summary, isLoading }: LoopChildRunReadState) {
  if (summary) {
    return (
      <LoopStatusMark
        className="max-w-full whitespace-normal wrap-anywhere"
        data-testid="loop-run-child-run-status"
        status={summary.status}
      />
    );
  }
  return isLoading ? <SkeletonText className="w-16 text-small-body" /> : null;
}

/**
 * Where the child is: its current step, why it sits there and for how long.
 * A step that did arrive stays on screen; only its absence is explained.
 */
function LoopRunChildRunStep({
  summary,
  isLoading,
  isError,
  rosterTruncated,
}: LoopChildRunReadState) {
  const locale = useLocale();

  const step = summary?.currentStep;
  if (!step && isError) return m.loops_couldnt_read_this_child_run_open_it_to({}, { locale });
  if (!step && rosterTruncated) {
    return m.loops_this_round_has_more_steps_than_a_row({}, { locale });
  }
  if (step) {
    return (
      <>
        <StateGlyph className="shrink-0" size="sm" state={step.chip.glyph} />
        <span className="min-w-0 wrap-anywhere">
          {m.loops_at({}, { locale })} <span className="text-fg-2">{step.name}</span>
          {step.detail}
          {summary.onStepLabel ? (
            <span
              className="inline-block max-w-full ps-1.5 tabular-nums text-subtle"
              data-testid="loop-run-child-run-on-step"
            >
              {`· ${summary.onStepLabel}`}
            </span>
          ) : null}
        </span>
      </>
    );
  }
  return isLoading ? <SkeletonText className="w-32 max-w-full text-form-hint" /> : null;
}

interface LoopRunChildRunRowProps {
  child: LoopStepChildRun;
  inputs: LoopChildRunInputs | undefined;
  depth: number;
}

/** One child run: who it is, where it is, and — a level down — what it started. */
function LoopRunChildRunRow({ child, inputs, depth }: LoopRunChildRunRowProps) {
  const bindingSearch = useWindowBindingSearch();
  const read = useLoopChildRun(child.runId);
  const grandchildren = read.summary?.childRuns ?? [];
  return (
    <li
      className={cn(
        "grid grid-cols-1 items-center gap-x-3 gap-y-1 py-2 @sm/child-runs:grid-cols-[minmax(0,1fr)_auto] @sm/child-runs:gap-y-0.5",
        depth === 0 && "px-3"
      )}
      data-child-run-id={child.runId}
      data-depth={depth}
      data-testid="loop-run-child-run"
    >
      <span className="flex min-w-0 flex-wrap items-baseline gap-x-1.5 gap-y-0.5">
        {child.slotLabel ? (
          <span className="min-w-0 wrap-anywhere text-small-body text-subtle">
            {humanizeLoopNodeId(child.slotLabel)}
          </span>
        ) : null}
        <Link
          className="min-w-0 wrap-anywhere text-small-body font-medium text-fg-strong underline-offset-3 hover:underline focus-visible:underline"
          data-testid="loop-run-child-run-link"
          params={{ runId: child.runId }}
          title={child.runId}
          search={bindingSearch}
          to="/loop-runs/$runId"
        >
          {read.summary?.loopName ?? child.runId}
        </Link>
        {inputs ? (
          <span
            className="min-w-0 truncate text-form-hint text-muted-foreground"
            data-testid="loop-run-child-run-inputs"
            title={inputs.title}
          >
            {inputs.label}
          </span>
        ) : null}
      </span>
      <span className="min-w-0 @sm/child-runs:justify-self-end">
        <LoopRunChildRunStatus {...read} />
      </span>
      <span
        className="flex min-w-0 items-start gap-1.5 wrap-anywhere text-form-hint text-muted-foreground"
        data-testid="loop-run-child-run-step"
      >
        <LoopRunChildRunStep {...read} />
      </span>
      <span
        className="min-w-0 wrap-anywhere font-mono text-mono-id tabular-nums text-subtle @sm/child-runs:justify-self-end"
        data-testid="loop-run-child-run-meta"
      >
        {read.summary?.metaLabel}
      </span>
      {grandchildren.length > 0 && depth < CHILD_RUNS_MAX_DEPTH ? (
        <LoopRunChildRuns
          className="col-span-full min-w-0 border-s border-line-soft ps-2"
          childRuns={grandchildren}
          depth={depth + 1}
        />
      ) : null}
    </li>
  );
}

interface LoopRunChildRunListProps {
  childRuns: readonly LoopStepChildRun[];
  depth: number;
  id: string;
}

/** The opened list: reads the visible children's inputs together to tell them apart. */
function LoopRunChildRunList({ childRuns, depth, id }: LoopRunChildRunListProps) {
  const locale = useLocale();

  const { workspaceId } = useLoopRunChildRead();
  const [showAll, setShowAll] = useState(false);
  const visible = showAll ? childRuns : childRuns.slice(0, CHILD_RUNS_VISIBLE_LIMIT);
  const hidden = childRuns.length - visible.length;
  const inputs = childRunInputLabels(
    useLoopChildRunInputs(
      workspaceId,
      visible.map(child => child.runId)
    )
  );
  return (
    <div className="mt-1" id={id}>
      <ul
        className={cn(
          "@container/child-runs flex flex-col divide-y divide-line-soft",
          // The first level is a recessed well under its step; a nested level
          // hangs from its parent row by the rule alone — never a card in a card.
          depth === 0 && "overflow-hidden rounded-md bg-sunken"
        )}
      >
        {visible.map(child => (
          <LoopRunChildRunRow
            child={child}
            depth={depth}
            inputs={inputs.get(child.runId)}
            key={child.key}
          />
        ))}
      </ul>
      {hidden > 0 ? (
        <Button
          className="-ms-2.5 mt-1 text-muted-foreground hover:text-fg"
          data-testid="loop-run-child-runs-more"
          onClick={() => setShowAll(true)}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.loops_show_hidden_more({ hidden }, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

export interface LoopRunChildRunsProps extends Omit<ComponentProps<"div">, "children"> {
  childRuns: readonly LoopStepChildRun[];
  /** Open on mount — the node panel, which exists to show one step in full. */
  defaultOpen?: boolean;
  /** Nesting level; a child run's own children open one level down. */
  depth?: number;
}

/**
 * The loop runs a step started, one disclosure below the step.
 *
 * Closed by default: the step's chip already says it is waiting on a child, and
 * the default read stays calm. Opening it reads each child where it lives —
 * the inputs that set it apart from its siblings, its status, the step it is on,
 * why it is parked there and for how long, and how far through it is — so a
 * stuck child shows up without leaving the parent. A child that started loops
 * of its own opens them the same way, a level down.
 */
export function LoopRunChildRuns({
  childRuns,
  defaultOpen = false,
  depth = 0,
  className,
  ...props
}: LoopRunChildRunsProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(defaultOpen);
  const listId = useId();
  if (childRuns.length === 0) return null;
  return (
    <div className={cn("mt-1", className)} data-testid="loop-run-child-runs" {...props}>
      <Button
        aria-controls={open ? listId : undefined}
        aria-expanded={open}
        className="-ms-2 text-muted-foreground hover:text-fg"
        data-testid="loop-run-child-runs-toggle"
        onClick={() => setOpen(value => !value)}
        size="sm"
        type="button"
        variant="ghost"
      >
        <ChevronRight
          aria-hidden="true"
          data-icon="inline-start"
          className={cn(
            "app-motion-safe:transition-transform duration-150 ease-out",
            open && "rotate-90"
          )}
        />
        {childRunsToggleLabel(childRuns.length, locale)}
      </Button>
      {open ? <LoopRunChildRunList childRuns={childRuns} depth={depth} id={listId} /> : null}
    </div>
  );
}
