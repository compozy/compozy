import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { Bot, ChevronRight, CornerDownRight } from "@compozy/ui/icons";

import { Icon, StateGlyph, cn, type StateGlyphState } from "@compozy/ui";

import type { AnnotatedGroupSummary } from "../../lib/session-annotated-fold";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import type { ChildSessionSignalState, ChildSessionSummary } from "../../lib/session-hierarchy";
import { isSessionRunning } from "../../lib/session-running";
import type { SessionSubagentCounts } from "../../lib/session-subagent-summary";
import {
  nextSessionThreadSegment,
  type SessionThreadSegment,
} from "../../lib/session-thread-branch";
import type { SessionPayload } from "../../types";
import { subagentChipState } from "../subagents/subagent-activity-signal";

export interface SessionListBranchToggleProps {
  session: SessionPayload;
  /** Child sessions that fold under the row (a revealed subagent never counts). */
  childCount: number;
  /** The most urgent child state while the child list is not showing; only escalations draw. */
  childSignal: ChildSessionSignalState | null;
  /** Activity for the ordinary children in this branch. */
  childSummary?: ChildSessionSummary | null;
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
  /** List rows place each control beside the metadata it describes. */
  render?: (controls: {
    activity?: React.ReactNode;
    trailing?: React.ReactNode;
  }) => React.ReactNode;
}

interface Indicator {
  segment: SessionThreadSegment;
  icon: typeof Bot | null;
  text: string;
  glyph: StateGlyphState | null;
  label: string;
  /** Activity beside a count-only button. The full summary is its accessible description. */
  detail?: string;
  /** Words rather than a count: sans text that truncates. */
  words?: boolean;
  panel?: boolean;
  counts?: { total: number; needsYou: number; working: number; idle?: number };
}

/**
 * Running work sits in the row's leading mark column (#1926), so the branch keeps
 * only what a fold must never hide: a descendant that needs you or failed.
 */
function escalation(glyph: StateGlyphState | null): StateGlyphState | null {
  return glyph === "attention" || glyph === "failed" ? glyph : null;
}

const pluralize = (count: number, singular: string, plural: string) =>
  `${count} ${count === 1 ? singular : plural}`;

/** The child-session indicator: group summary, nested "+N" chip, or plain count. */
function childIndicator(
  {
    session,
    childCount,
    childSignal,
    childSummary,
    segment,
    summary,
    nested,
  }: Pick<
    SessionListBranchToggleProps,
    "session" | "childCount" | "childSignal" | "childSummary" | "segment" | "summary" | "nested"
  >,
  locale: Locale
): Indicator | null {
  if (childCount <= 0) return null;
  if (summary) {
    return {
      segment: "children",
      icon: summary.icon,
      text: summary.text,
      glyph: null,
      label: summary.text,
      panel: true,
      counts: summary.ended
        ? undefined
        : {
            total: summary.total,
            needsYou: summary.needsYou,
            working: session.annotated?.working ?? 0,
          },
      words: true,
    };
  }
  if (nested) {
    return {
      segment: "children",
      icon: null,
      text: `+${childCount}`,
      glyph: null,
      label: m.session_sidebar_value_under_detail1(
        {
          value: pluralize(
            childCount,
            m.session_sidebar_nested_session({}, { locale }),
            m.session_sidebar_nested_session_many({}, { locale })
          ),
          detail1: getSessionDisplayTitle(session, undefined, locale),
        },
        { locale }
      ),
      words: true,
    };
  }
  if (childSummary) {
    const announceActivity =
      segment !== "children" && (childSummary.needsYou > 0 || childSummary.working > 0);
    return {
      segment: "children",
      icon: CornerDownRight,
      text: childSummary.text,
      glyph: escalation(childSignal),
      label: announceActivity
        ? childSummary.text
        : pluralize(
            childCount,
            m.session_sidebar_child_session({}, { locale }),
            m.session_sidebar_child_session_many({}, { locale })
          ),
      detail: announceActivity ? undefined : childSummary.activity,
      counts: { total: childCount, ...childSummary },
      words: true,
    };
  }
  return {
    segment: "children",
    icon: CornerDownRight,
    text: String(childCount),
    glyph: escalation(childSignal),
    label: pluralize(
      childCount,
      m.session_sidebar_child_session({}, { locale }),
      m.session_sidebar_child_session_many({}, { locale })
    ),
  };
}

function subagentIndicator(
  session: SessionPayload,
  subagentCounts: SessionSubagentCounts | null,
  locale: Locale
): Indicator | null {
  if (subagentCounts === null) return null;
  const chip = subagentChipState(subagentCounts, isSessionRunning(session), locale);
  return {
    segment: "subagents",
    icon: Bot,
    text: chip?.text ?? String(subagentCounts.total),
    glyph: escalation(chip?.glyph ?? null),
    label:
      chip?.ariaLabel ??
      pluralize(
        subagentCounts.total,
        m.session_sidebar_subagent_2({}, { locale }),
        m.session_sidebar_subagent_many({}, { locale })
      ),
  };
}

const INDICATOR =
  "inline-flex h-5 min-w-0 items-center gap-1 rounded-sm px-1 text-eyebrow text-fg-2 tabular-nums outline-none transition-colors duration-fast ease-out hover:bg-fg/10 hover:text-fg focus-visible:shadow-focus-ring motion-reduce:transition-none aria-expanded:bg-fg/10";

// Three activity labels would leave only the first project letter at the default width.
function countLayout({ counts }: Indicator) {
  return counts?.needsYou && counts.working && counts.idle
    ? { words: "@[384px]/row:inline", counters: "@[384px]/row:hidden" }
    : { words: "@[313px]/row:inline", counters: "@[313px]/row:hidden" };
}

/** Keep both buttons on the same branch state, even when they occupy different lines. */
function sessionListBranchControls(props: SessionListBranchToggleProps, locale: Locale) {
  const { session, segment, branchId, testIdPrefix, onChange } = props;
  const child = childIndicator(props, locale);
  const subagent = subagentIndicator(session, props.subagentCounts, locale);
  const both = Boolean(child && subagent);
  const toggleTestId = testIdPrefix + "-thread-toggle-" + session.id;
  const press = (clicked: SessionThreadSegment | "chevron") =>
    onChange(nextSessionThreadSegment(segment, clicked, child !== null));
  function control(indicator: Indicator) {
    const open = segment === indicator.segment;
    const label =
      !both && indicator.segment === "children"
        ? m.session_sidebar_toggle({}, { locale }) + indicator.label
        : indicator.label;
    return (
      <button
        type="button"
        className={INDICATOR}
        aria-expanded={open}
        aria-controls={branchId}
        aria-label={label}
        title={indicator.counts ? indicator.text : indicator.label}
        aria-description={indicator.detail ? indicator.text : undefined}
        data-slot="session-branch-toggle"
        data-segment={indicator.segment}
        data-state={indicator.glyph ?? undefined}
        data-testid={
          both ? testIdPrefix + "-branch-" + indicator.segment + "-" + session.id : toggleTestId
        }
        onClick={() => press(indicator.segment)}
      >
        <IndicatorBody indicator={indicator} />
        {!both || indicator.segment === "children" ? <Chevron open={open} /> : null}
      </button>
    );
  }
  return {
    activity: child ? (
      <>
        {child.detail ? (
          <span
            aria-hidden="true"
            className={cn("me-1 hidden truncate text-subtle", countLayout(child).words)}
          >
            {child.detail}
          </span>
        ) : null}
        {control(child)}
      </>
    ) : undefined,
    trailing: subagent ? (
      <>
        {control(subagent)}
        {both ? (
          <button
            type="button"
            className={cn(INDICATOR, "shrink-0 ps-0")}
            aria-expanded={segment !== null}
            aria-controls={branchId}
            aria-label={m.session_sidebar_toggle_child_sessions_and_subagents({}, { locale })}
            data-testid={toggleTestId}
            onClick={() => press("chevron")}
          >
            <Chevron open={segment !== null} />
          </button>
        ) : null}
      </>
    ) : undefined,
  };
}

/** Compact surfaces keep both controls in one slot. */
export function SessionListBranchToggle(props: SessionListBranchToggleProps) {
  const locale = useLocale();

  const controls = sessionListBranchControls(props, locale);
  if (props.render) return props.render(controls);
  const { activity, trailing } = controls;
  return (
    <>
      {activity}
      {trailing}
    </>
  );
}

/**
 * An annotated group head with nothing to unfold: the panel mark and its summary. The row target or
 * the card that holds it already says the summary in its accessible name.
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
      aria-hidden="true"
      className="inline-flex min-w-0 items-center gap-1 text-eyebrow text-subtle"
      title={summary.text}
      data-slot="session-group-summary"
      data-testid={`${testIdPrefix}-group-summary-${session.id}`}
    >
      <Icon as={summary.icon} size="sm" aria-hidden="true" className="shrink-0 text-subtle" />
      <span className="truncate">{summary.text}</span>
    </span>
  );
}

function IndicatorBody({ indicator }: { indicator: Indicator }) {
  const counts = indicator.counts;
  if (counts && indicator.icon) {
    const layout = countLayout(indicator);
    return (
      <>
        {indicator.panel ? (
          <Icon
            as={indicator.icon}
            size="sm"
            aria-hidden="true"
            className={cn("hidden shrink-0 text-subtle", layout.words)}
          />
        ) : null}
        <span className={cn("hidden truncate", layout.words)} data-slot="session-group-summary">
          {indicator.label}
        </span>
        <span
          className={cn(
            "flex h-4 min-w-0 flex-wrap items-center justify-end gap-1 overflow-hidden @max-[224px]/row:*:gap-0.5",
            layout.counters
          )}
          aria-hidden="true"
        >
          <span className="inline-flex shrink-0 items-center gap-1">
            <Icon as={indicator.icon} size="sm" className="text-subtle" />
            {counts.total}
          </span>
          {counts.needsYou > 0 ? (
            <span className="inline-flex shrink-0 items-center gap-1">
              <StateGlyph state="attention" size="sm" />
              {counts.needsYou}
            </span>
          ) : null}
          {counts.working > 0 ? (
            <span className="inline-flex shrink-0 items-center gap-1">
              <StateGlyph state="running" size="sm" />
              {counts.working}
            </span>
          ) : null}
          {counts.idle ? (
            <span className="inline-flex shrink-0 items-center gap-1">
              <StateGlyph state="idle" size="sm" />
              {counts.idle}
            </span>
          ) : null}
        </span>
        {indicator.glyph === "failed" ? <StateGlyph size="sm" state="failed" /> : null}
      </>
    );
  }
  return (
    <>
      {indicator.icon ? (
        <Icon as={indicator.icon} size="sm" aria-hidden="true" className="shrink-0 text-subtle" />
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
