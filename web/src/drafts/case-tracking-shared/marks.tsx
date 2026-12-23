/** Small marks shared by the directions: outcome glyphs, agent faces and evidence lines. */
import {
  Activity,
  Check,
  CircleHelp,
  GitPullRequest,
  Radar,
  TriangleAlert,
  type LucideIcon,
} from "@compozy/ui/icons";

import { cn, StateGlyph, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { EVIDENCE_DASH, EVIDENCE_STROKE } from "./evidence-style";
import { ATTEMPT_GLYPH, EVIDENCE } from "./labels";
import type { AttemptStatus, Evidence, Step } from "./model";

/** Finished work stays neutral, so failures and waits are the only colored marks. */
export function OutcomeMark({ status, className }: { status: AttemptStatus; className?: string }) {
  if (status === "completed") {
    return <Check aria-hidden="true" className={cn("size-3.5 shrink-0 text-fg-2", className)} />;
  }
  if (status === "unknown") {
    return (
      <CircleHelp aria-hidden="true" className={cn("size-3.5 shrink-0 text-subtle", className)} />
    );
  }
  // Same hue as "Needs you" in the token set, so the shape carries the difference.
  if (status === "stalled") {
    return (
      <TriangleAlert
        aria-hidden="true"
        className={cn("size-3.5 shrink-0 text-warning", className)}
      />
    );
  }
  return <StateGlyph className={className} state={ATTEMPT_GLYPH[status]} />;
}

const STEP_ICON: Partial<Record<Step["kind"], LucideIcon>> = {
  origin: Radar,
  outcome: GitPullRequest,
};

/** An agent shows its avatar; the origin and the outcome show a plain icon plate. */
export function StepFace({ step, size = 28 }: { step: Step; size?: number }) {
  if (step.kind === "agent") {
    const seed = step.agent_name ?? step.label;
    return (
      <AgentAvatar
        appearance={{ avatar: "generated", seed }}
        label={step.label}
        quietIdle
        size={size}
        state="unknown"
      />
    );
  }
  const Glyph = STEP_ICON[step.kind] ?? Activity;
  return (
    <span
      aria-hidden="true"
      className="grid shrink-0 place-items-center rounded-md bg-surface-2 text-fg-2"
      style={{ height: size, width: size }}
    >
      <Glyph className={size < 24 ? "size-3" : "size-4"} />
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
  if (evidence === "recorded") return null;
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
        {EVIDENCE[evidence].label}
      </TooltipTrigger>
      <TooltipContent className="max-w-64 whitespace-normal">
        {EVIDENCE[evidence].help}
      </TooltipContent>
    </Tooltip>
  );
}

const LEGEND: readonly Evidence[] = ["recorded", "derived", "unknown"];

export function EvidenceLegend({ className }: { className?: string }) {
  return (
    <ul
      aria-label="How each link is known"
      className={cn(
        "m-0 flex list-none flex-wrap items-center gap-x-5 gap-y-1.5 p-0 text-xs text-muted-foreground",
        className
      )}
    >
      {LEGEND.map(evidence => (
        <li
          className="inline-flex items-center gap-2"
          key={evidence}
          title={EVIDENCE[evidence].help}
        >
          <EvidenceLine evidence={evidence} />
          {EVIDENCE[evidence].label}
        </li>
      ))}
    </ul>
  );
}
