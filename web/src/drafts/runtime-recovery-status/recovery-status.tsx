/**
 * The runtime's session recovery after a restart, as the menubar's status pill. It replaces the
 * floating banner that covered the top of the windows: the pill says how far the recovery is, and
 * its tooltip lists every step, marks the current one and says what works meanwhile.
 */
import {
  Pill,
  Spinner,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import { RECOVERY_STEPS, type RecoveryStepId } from "./steps";

const DEFAULT_LABEL = "Resuming your sessions";
/** The pill keeps one short, steady label; the tooltip names the current step. */
const PILL_LABEL = "Resuming";
const WHAT_WORKS = "You can read your sessions now. Sending opens again when this finishes.";

export interface RecoveryStatusProps {
  /** The runtime's current step; undefined for a step with no name here. */
  step?: RecoveryStepId;
  /** Small screens keep the spinner and the count only. */
  compact?: boolean;
  /** Static states hold the tooltip open. */
  open?: boolean;
}

export function RecoveryStatus({ step, compact = false, open }: RecoveryStatusProps) {
  const index = step ? RECOVERY_STEPS.findIndex(item => item.id === step) : -1;
  const named = index >= 0;
  const label = named ? RECOVERY_STEPS[index]!.label : DEFAULT_LABEL;
  const count = named ? `${index + 1}/${RECOVERY_STEPS.length}` : null;
  const pill = (
    <Pill
      aria-atomic="true"
      aria-label={named ? `${label}, step ${index + 1} of ${RECOVERY_STEPS.length}` : label}
      aria-live="polite"
      className="shrink-0 gap-1.5"
      data-slot="runtime-recovery-status"
      form="plain"
      role="status"
      size="sm"
      tone="neutral"
    >
      <Spinner aria-hidden="true" className="size-3.5 text-muted-foreground" role={undefined} />
      {compact && count ? null : <span>{PILL_LABEL}</span>}
      {count ? (
        <span className={cn("tabular-nums", compact ? "text-fg" : "text-subtle")}>{count}</span>
      ) : null}
    </Pill>
  );
  return (
    <Tooltip open={open}>
      <TooltipTrigger render={pill} />
      <TooltipContent
        align="end"
        className="w-72 max-w-none flex-col items-stretch gap-2.5 px-3.5 py-3 text-meta font-normal"
        side="bottom"
      >
        <span className="flex flex-col gap-1">
          <span className="text-small-body font-semibold text-fg-strong">
            Resuming after a restart
          </span>
          <span className="text-muted-foreground">{WHAT_WORKS}</span>
        </span>
        {named ? <RecoverySteps current={index} /> : null}
      </TooltipContent>
    </Tooltip>
  );
}

function RecoverySteps({ current }: { current: number }) {
  return (
    <ol className="flex flex-col gap-1.5" data-slot="runtime-recovery-steps">
      {RECOVERY_STEPS.map((item, position) => {
        const state = position < current ? "done" : position === current ? "running" : "idle";
        return (
          <li
            className={cn(
              "flex items-center gap-2",
              state === "running"
                ? "text-fg"
                : state === "done"
                  ? "text-muted-foreground"
                  : "text-subtle"
            )}
            data-state={state}
            key={item.id}
          >
            <StateGlyph size="sm" state={state} />
            {item.label}
          </li>
        );
      })}
    </ol>
  );
}
