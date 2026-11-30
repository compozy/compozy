import {
  Pill,
  Spinner,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import { DAEMON_RECOVERY_STEPS, type DaemonRecovery } from "../lib/daemon-readiness";

/** The pill keeps one short, steady label; the tooltip names the current step. */
const PILL_LABEL = "Resuming";
const WHAT_WORKS = "You can read your sessions now. Sending opens again when this finishes.";

export interface DaemonRecoveryStatusProps {
  recovery: DaemonRecovery;
  /** Opens the tooltip on mount, for static review states. */
  defaultOpen?: boolean;
}

/**
 * The menubar status pill while the runtime is back after a restart and still resumes sessions.
 * The pill shows how far the recovery is. Its tooltip lists every step, marks the current one and
 * says that reading works and sending opens when recovery ends.
 */
export function DaemonRecoveryStatus({ recovery, defaultOpen }: DaemonRecoveryStatusProps) {
  const { label, stepIndex } = recovery;
  const total = DAEMON_RECOVERY_STEPS.length;
  const position = stepIndex === null ? null : stepIndex + 1;
  const pill = (
    <Pill
      aria-atomic="true"
      aria-label={position === null ? label : `${label}, step ${position} of ${total}`}
      aria-live="polite"
      className="shrink-0 gap-1.5"
      data-testid="daemon-recovery-status"
      form="plain"
      role="status"
      size="sm"
      // Focus opens the tooltip, which holds the only line about sending, for keyboard users too.
      tabIndex={0}
      tone="neutral"
    >
      <Spinner aria-hidden="true" className="size-3.5 text-muted-foreground" role={undefined} />
      <span>{PILL_LABEL}</span>
      {position === null ? null : (
        <span className="text-subtle tabular-nums">
          {position}/{total}
        </span>
      )}
    </Pill>
  );
  return (
    <Tooltip defaultOpen={defaultOpen}>
      <TooltipTrigger render={pill} />
      <TooltipContent
        align="end"
        className="w-72 max-w-none flex-col items-stretch gap-2.5 px-3.5 py-3 text-meta font-normal"
        data-testid="daemon-recovery-status-details"
        side="bottom"
      >
        <span className="flex flex-col gap-1">
          <span className="text-small-body font-semibold text-fg-strong">
            Resuming after a restart
          </span>
          <span className="text-muted-foreground">{WHAT_WORKS}</span>
        </span>
        {stepIndex === null ? null : <DaemonRecoverySteps current={stepIndex} />}
      </TooltipContent>
    </Tooltip>
  );
}

function DaemonRecoverySteps({ current }: { current: number }) {
  return (
    <ol className="flex flex-col gap-1.5" data-slot="daemon-recovery-steps">
      {DAEMON_RECOVERY_STEPS.map((step, index) => {
        const state = index < current ? "done" : index === current ? "running" : "idle";
        return (
          <li
            aria-current={state === "running" ? "step" : undefined}
            className={cn(
              "flex items-center gap-2",
              state === "running"
                ? "text-fg"
                : state === "done"
                  ? "text-muted-foreground"
                  : "text-subtle"
            )}
            data-state={state}
            key={step.id}
          >
            <StateGlyph size="sm" state={state} />
            {step.label}
          </li>
        );
      })}
    </ol>
  );
}
