/** Small marks shared by the screens: outcome glyphs, agent faces and evidence lines. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import {
  Activity,
  Check,
  CircleHelp,
  Clock,
  ClipboardCheck,
  GitPullRequest,
  Lock,
  Radar,
  RotateCcw,
  TriangleAlert,
} from "@compozy/ui/icons";

import { cn, StateGlyph, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { EVIDENCE_DASH, EVIDENCE_STROKE } from "./evidence-style";
import {
  ATTEMPT_GLYPH,
  caseStateLabel,
  evidenceText,
  outcomeCount,
  type CountedStatus,
} from "./labels";
import type { CaseOutcome, CaseState, Evidence, Step } from "./model";
import { isDeniedStep, type OutcomeCount } from "./selectors";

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
    // Same hue as "Needs you" in the token set, so the shape carries the difference.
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
      return <StateGlyph className={className} state="done" />;
    case "settled":
      return <StateGlyph className={className} state="idle" />;
    case "unknown":
      return <OutcomeMark className={className} status="unknown" />;
    default:
      return <OutcomeMark className={className} status="completed" />;
  }
}

export function CaseStateLabel({
  state,
  withResult = false,
  className,
}: {
  state: CaseState;
  /** The case shows a result, whatever its strength. */
  withResult?: boolean;
  className?: string;
}) {
  const locale = useLocale();
  return (
    <span className={cn("inline-flex items-baseline gap-1.5", className)}>
      <CaseStateMark className="self-center" state={state} />
      {caseStateLabel(state, locale, withResult)}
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

type StepLook = Pick<Step, "kind" | "label" | "agent_name" | "accessible">;

function StepIcon({
  step,
  result,
  className,
}: {
  step: StepLook;
  result?: CaseOutcome | null;
  className: string;
}) {
  if (isDeniedStep(step)) return <Lock className={className} />;
  if (step.kind === "origin") return <Radar className={className} />;
  if (step.kind !== "outcome") return <Activity className={className} />;
  return result?.kind === "pull_request" ? (
    <GitPullRequest className={className} />
  ) : (
    <ClipboardCheck className={className} />
  );
}

/** An agent shows its avatar. The origin, the result and work without access show a plain icon plate. */
export function StepFace({
  step,
  size = 28,
  result,
}: {
  step: StepLook;
  /** What a result entry shows. */
  result?: CaseOutcome | null;
  size?: number;
}) {
  if (step.kind === "agent" && !isDeniedStep(step)) {
    return (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: step.agent_name ?? step.label }}
        label={step.label}
        quietIdle
        size={size}
        state="unknown"
      />
    );
  }
  return (
    <span
      aria-hidden="true"
      className="grid shrink-0 place-items-center rounded-md bg-surface-2 text-fg-2"
      style={{ height: size, width: size }}
    >
      <StepIcon className={size < 24 ? "size-3" : "size-4"} result={result} step={step} />
    </span>
  );
}

export function EvidenceLine({ evidence }: { evidence: Evidence }) {
  return (
    <svg aria-hidden="true" className="h-2 w-7 shrink-0" viewBox="0 0 28 8">
      <line
        stroke={EVIDENCE_STROKE[evidence]}
        strokeDasharray={EVIDENCE_DASH[evidence]}
        strokeLinecap="round"
        strokeWidth={evidence === "unknown" ? 2 : 1.5}
        x1="1"
        x2="27"
        y1="4"
        y2="4"
      />
    </svg>
  );
}

/** Names a link that is not a stored fact. A recorded link stays silent. */
export function EvidenceTag({ evidence }: { evidence: Evidence }) {
  const locale = useLocale();
  if (evidence === "recorded") return null;
  const text = evidenceText(evidence, locale);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            className="inline-flex shrink-0 cursor-help items-center gap-1.5 rounded-xs text-xs text-muted-foreground outline-none focus-visible:shadow-focus-ring"
            type="button"
          />
        }
      >
        <EvidenceLine evidence={evidence} />
        {text.label}
      </TooltipTrigger>
      <TooltipContent className="max-w-64 whitespace-normal">{text.help}</TooltipContent>
    </Tooltip>
  );
}

const LEGEND: readonly Evidence[] = ["recorded", "derived", "unknown"];

function legend(locale: Locale) {
  return LEGEND.map(evidence => ({ evidence, ...evidenceText(evidence, locale) }));
}

export function EvidenceLegend({ className }: { className?: string }) {
  const locale = useLocale();
  return (
    <ul
      aria-label={m.cases_evidence_legend({}, { locale })}
      className={cn(
        "m-0 flex list-none flex-wrap items-center gap-x-5 gap-y-1.5 p-0 text-xs text-muted-foreground",
        className
      )}
    >
      {legend(locale).map(({ evidence, label, help }) => (
        <li className="inline-flex items-center gap-2" key={evidence} title={help}>
          <EvidenceLine evidence={evidence} />
          {label}
        </li>
      ))}
    </ul>
  );
}
