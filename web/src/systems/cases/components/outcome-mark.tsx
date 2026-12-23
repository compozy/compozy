/** Outcome glyphs. Stuck and "Needs you" share a hue in the dark theme, so the shape tells them apart. */
import { useLocale } from "@compozy/i18n/react";
import { Check, CircleHelp, Clock, RotateCcw, TriangleAlert } from "@compozy/ui/icons";

import { cn, StateGlyph } from "@compozy/ui";

import {
  ATTEMPT_GLYPH,
  caseStateText,
  outcomeCount,
  type CountedStatus,
  type StateFacts,
} from "../lib/labels";
import type { OutcomeCount } from "../lib/selectors";
import { caseStateOf, type CaseState } from "../types";

/** Finished work stays neutral, so failures and waits are the only colored marks. */
export function OutcomeMark({ status, className }: { status: CountedStatus; className?: string }) {
  const size = cn("size-3.5 shrink-0", className);
  switch (status) {
    case "completed":
      return <Check aria-hidden="true" className={cn(size, "text-fg-2")} />;
    case "unknown":
      return <CircleHelp aria-hidden="true" className={cn(size, "text-subtle")} />;
    case "waiting":
      return <Clock aria-hidden="true" className={cn(size, "text-subtle")} />;
    case "needs_you":
      return <StateGlyph className={className} state="attention" />;
    case "stalled":
      return <TriangleAlert aria-hidden="true" className={cn(size, "text-warning")} />;
    default:
      return <StateGlyph className={className} state={ATTEMPT_GLYPH[status]} />;
  }
}

/** A merged pull request delivers a change. It does not prove that the problem stopped. */
export function CaseStateMark({ state, className }: { state: CaseState; className?: string }) {
  switch (state) {
    case "in_progress":
      return <OutcomeMark className={className} status="running" />;
    case "needs_operator":
      return <OutcomeMark className={className} status="needs_you" />;
    case "stalled":
      return <OutcomeMark className={className} status="stalled" />;
    case "regressed":
      return (
        <RotateCcw aria-hidden="true" className={cn("size-3.5 shrink-0 text-warning", className)} />
      );
    case "failed":
      return <OutcomeMark className={className} status="failed" />;
    case "resolved":
      return <StateGlyph className={cn("text-success", className)} state="done" />;
    case "settled":
      return <StateGlyph className={className} state="idle" />;
    case "unknown":
      return <OutcomeMark className={className} status="unknown" />;
    default:
      return <OutcomeMark className={className} status="completed" />;
  }
}

/** The state of a case with its mark: the words carry it, never the color alone. */
export function CaseStateLabel({ data, className }: { data: StateFacts; className?: string }) {
  const locale = useLocale();
  return (
    <span
      className={cn("inline-flex items-baseline gap-1.5", className)}
      data-state={caseStateOf(data.state)}
    >
      <CaseStateMark className="self-center" state={caseStateOf(data.state)} />
      {caseStateText(data, locale)}
    </span>
  );
}

/** `2 failed`, `1 got stuck`: every outcome with its count, worst first. */
export function OutcomeCounts({ outcomes }: { outcomes: readonly OutcomeCount[] }) {
  const locale = useLocale();
  return outcomes.map(({ status, count }) => (
    <span className="inline-flex items-center gap-1.5 text-muted-foreground" key={status}>
      <OutcomeMark className="size-3" status={status} />
      {outcomeCount(status, count, locale)}
    </span>
  ));
}
