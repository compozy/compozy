import { Bot, ChevronRight, CornerDownRight } from "@compozy/ui/icons";

import {
  Icon,
  SEGMENT_PILL_TARGET,
  SegmentPill,
  StateGlyph,
  cn,
  type StateGlyphState,
} from "@compozy/ui";

import type { AnnotatedGroupSummary } from "../../lib/session-annotated-fold";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import type { ChildSessionSignalState, FoldedChildSummary } from "../../lib/session-hierarchy";
import { isSessionRunning } from "../../lib/session-running";
import type { SessionSubagentCounts } from "../../lib/session-subagent-summary";
import {
  nextSessionThreadSegment,
  type SessionThreadSegment,
} from "../../lib/session-thread-branch";
import type { SessionPayload } from "../../types";
import { subagentChipState } from "../subagents/subagent-format";

export interface SessionListBranchToggleProps {
  session: SessionPayload;
  /** Child sessions that fold under the row (a revealed subagent never counts). */
  childCount: number;
  /** The most urgent child state while the child list is not showing; only escalations draw. */
  childSignal: ChildSessionSignalState | null;
  /**
   * A folded branch's live children in words ("3 sessions · 1 needs you"); null while the branch
   * shows or when every child rests.
   */
  childSummary?: FoldedChildSummary | null;
  subagentCounts: SessionSubagentCounts | null;
  /**
   * An annotated group head's summary (US-018): the panel mark and "{n} members · {m} need you"
   * name the child indicator. Its leading mark carries the attention, so no glyph draws here.
   */
  summary?: AnnotatedGroupSummary | null;
  /**
   * An annotated member's nested rows (helpers): a "+N" chip with no icon and no glyph, since the
   * member's leading mark carries their escalation while they are folded.
   */
  nested?: boolean;
  segment: SessionThreadSegment | null;
  onChange: (segment: SessionThreadSegment | null) => void;
  /** The branch region the toggle shows and folds. */
  branchId: string;
  testIdPrefix: string;
}

interface Indicator {
  segment: SessionThreadSegment;
  icon: typeof Bot | null;
  text: string;
  glyph: StateGlyphState | null;
  label: string;
  /** Words rather than a count: sans text that truncates. */
  words?: boolean;
}

/**
 * Running work sits in the row's leading mark column (#1926), so the branch keeps
 * only what a fold must never hide: a descendant that needs you or failed.
 */
function escalation(glyph: StateGlyphState | null): StateGlyphState | null {
  return glyph === "attention" || glyph === "failed" ? glyph : null;
}

const pluralize = (count: number, noun: string) => `${count} ${noun}${count === 1 ? "" : "s"}`;

/** The child-session indicator: group summary, nested "+N" chip, or plain count. */
function childIndicator({
  session,
  childCount,
  childSignal,
  childSummary,
  summary,
  nested,
}: Pick<
  SessionListBranchToggleProps,
  "session" | "childCount" | "childSignal" | "childSummary" | "summary" | "nested"
>): Indicator | null {
  if (childCount <= 0) return null;
  if (summary) {
    return {
      segment: "children",
      icon: summary.icon,
      text: summary.text,
      glyph: null,
      label: summary.text,
      words: true,
    };
  }
  if (nested) {
    return {
      segment: "children",
      icon: null,
      text: `+${childCount}`,
      glyph: null,
      label: `${pluralize(childCount, "nested session")} under ${getSessionDisplayTitle(session)}`,
      words: true,
    };
  }
  if (childSummary) {
    return {
      segment: "children",
      icon: CornerDownRight,
      text: childSummary.text,
      glyph: escalation(childSignal),
      label: childSummary.text,
      words: true,
    };
  }
  return {
    segment: "children",
    icon: CornerDownRight,
    text: String(childCount),
    glyph: escalation(childSignal),
    label: pluralize(childCount, "child session"),
  };
}

function subagentIndicator(
  session: SessionPayload,
  subagentCounts: SessionSubagentCounts | null
): Indicator | null {
  if (subagentCounts === null) return null;
  const chip = subagentChipState(subagentCounts, isSessionRunning(session));
  return {
    segment: "subagents",
    icon: Bot,
    text: chip?.text ?? String(subagentCounts.total),
    glyph: escalation(chip?.glyph ?? null),
    label: chip?.ariaLabel ?? pluralize(subagentCounts.total, "subagent"),
  };
}

function segmentPillIndex(segment: SessionThreadSegment | null): number | null {
  if (segment === null) return null;
  return segment === "children" ? 0 : 1;
}

interface BranchToggleViewProps {
  session: SessionPayload;
  segment: SessionThreadSegment | null;
  branchId: string;
  testIdPrefix: string;
  press: (clicked: SessionThreadSegment | "chevron") => void;
}

/** One kind of descendant: the indicator and the chevron are a single toggle. */
function SingleBranchToggle({
  indicator,
  segment,
  branchId,
  press,
  toggleTestId,
}: Omit<BranchToggleViewProps, "session" | "testIdPrefix"> & {
  indicator: Indicator;
  toggleTestId: string;
}) {
  return (
    <button
      type="button"
      className={cn(INDICATOR, "hover:bg-surface-2", indicator.words && "min-w-0")}
      aria-expanded={segment !== null}
      aria-controls={branchId}
      aria-label={indicator.segment === "children" ? `Toggle ${indicator.label}` : indicator.label}
      data-slot="session-branch-toggle"
      data-segment={indicator.segment}
      data-state={indicator.glyph ?? undefined}
      data-testid={toggleTestId}
      onClick={() => press("chevron")}
    >
      <IndicatorBody indicator={indicator} />
      <Chevron open={segment !== null} />
    </button>
  );
}

/** Both kinds: segments a rubber pill travels between, plus one fold chevron. */
function SegmentedBranchToggle({
  indicators,
  session,
  segment,
  branchId,
  testIdPrefix,
  press,
  toggleTestId,
}: BranchToggleViewProps & { indicators: readonly Indicator[]; toggleTestId: string }) {
  return (
    <span className="inline-flex items-center" data-slot="session-branch-toggle">
      <span
        role="group"
        aria-label="Child sessions and subagents"
        className="relative inline-flex items-center"
      >
        {indicators.map(indicator => (
          <button
            key={indicator.segment}
            type="button"
            {...{ [SEGMENT_PILL_TARGET]: "" }}
            className={cn(INDICATOR, "relative z-10", segment === indicator.segment && "text-fg")}
            aria-expanded={segment === indicator.segment}
            aria-controls={branchId}
            aria-label={indicator.label}
            data-segment={indicator.segment}
            data-state={indicator.glyph ?? undefined}
            data-testid={`${testIdPrefix}-branch-${indicator.segment}-${session.id}`}
            onClick={() => press(indicator.segment)}
          >
            <IndicatorBody indicator={indicator} />
          </button>
        ))}
        {/* The row's own hover and selected plates are surface-2/selected: the pill steps above both. */}
        <SegmentPill index={segmentPillIndex(segment)} className="bg-line-strong" />
      </span>
      <button
        type="button"
        className={cn(INDICATOR, "px-1 hover:bg-surface-2")}
        aria-expanded={segment !== null}
        aria-controls={branchId}
        aria-label="Toggle child sessions and subagents"
        data-testid={toggleTestId}
        onClick={() => press("chevron")}
      >
        <Chevron open={segment !== null} />
      </button>
    </span>
  );
}

/**
 * The meta line's branch control: one discreet indicator per kind of
 * descendant (child sessions, subagents), with an escalation glyph only when one
 * needs you or failed, and one chevron for the fold. With
 * one kind the indicator and chevron are a single toggle; with both, the
 * indicators become segments a rubber pill travels between, and the selected
 * segment folds the branch when pressed again.
 */
export function SessionListBranchToggle({
  session,
  childCount,
  childSignal,
  childSummary = null,
  subagentCounts,
  summary,
  nested = false,
  segment,
  onChange,
  branchId,
  testIdPrefix,
}: SessionListBranchToggleProps) {
  const indicators = [
    childIndicator({ session, childCount, childSignal, childSummary, summary, nested }),
    subagentIndicator(session, subagentCounts),
  ].filter((indicator): indicator is Indicator => indicator !== null);
  const press = (clicked: SessionThreadSegment | "chevron") =>
    onChange(nextSessionThreadSegment(segment, clicked, childCount > 0));
  const toggleTestId = `${testIdPrefix}-thread-toggle-${session.id}`;
  const only = indicators.length === 1 ? indicators[0] : undefined;
  if (indicators.length === 0) return null;

  if (only) {
    return (
      <SingleBranchToggle
        branchId={branchId}
        indicator={only}
        press={press}
        segment={segment}
        toggleTestId={toggleTestId}
      />
    );
  }

  return (
    <SegmentedBranchToggle
      branchId={branchId}
      indicators={indicators}
      press={press}
      segment={segment}
      session={session}
      testIdPrefix={testIdPrefix}
      toggleTestId={toggleTestId}
    />
  );
}

const INDICATOR =
  "inline-flex h-5 shrink-0 items-center gap-1 rounded-pill px-1.5 font-mono text-micro text-subtle tabular-nums outline-none transition-colors duration-fast ease-out hover:text-fg focus-visible:shadow-focus-ring motion-reduce:transition-none";

/**
 * An annotated group head with no child rows on this page: the panel mark and its summary, read
 * from the catalog rollup, with nothing to unfold.
 */
export function SessionListGroupSummary({
  session,
  summary,
  testIdPrefix,
}: {
  session: SessionPayload;
  summary: AnnotatedGroupSummary;
  testIdPrefix: string;
}) {
  return (
    <span
      className={cn(INDICATOR, "min-w-0 font-sans hover:text-subtle")}
      data-slot="session-group-summary"
      data-testid={`${testIdPrefix}-group-summary-${session.id}`}
    >
      <Icon as={summary.icon} size="xs" aria-hidden="true" className="shrink-0 text-subtle" />
      <span className="truncate">{summary.text}</span>
    </span>
  );
}

function IndicatorBody({ indicator }: { indicator: Indicator }) {
  return (
    <>
      {indicator.icon ? (
        <Icon as={indicator.icon} size="xs" aria-hidden="true" className="shrink-0 text-subtle" />
      ) : null}
      {indicator.words ? (
        <span className="truncate font-sans" data-slot="session-group-summary">
          {indicator.text}
        </span>
      ) : (
        indicator.text
      )}
      {indicator.glyph !== null ? <StateGlyph size="sm" state={indicator.glyph} /> : null}
    </>
  );
}

function Chevron({ open }: { open: boolean }) {
  return (
    <Icon
      as={ChevronRight}
      size="sm"
      aria-hidden="true"
      className={cn(
        "transition-transform duration-base ease-out motion-reduce:transition-none",
        open && "rotate-90"
      )}
    />
  );
}
