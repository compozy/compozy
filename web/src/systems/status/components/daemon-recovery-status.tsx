import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";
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
  const locale = useLocale();

  const [open, setOpen] = useState(defaultOpen ?? false);
  const openedByTouch = useRef(false);
  const { label, stepIndex } = recovery;
  const total = DAEMON_RECOVERY_STEPS.length;
  const position = stepIndex === null ? null : stepIndex + 1;
  const pill = (
    <Pill
      aria-atomic="true"
      aria-label={
        position === null
          ? label
          : m.web_core_label_step_position_of_total({ label, position, total }, { locale })
      }
      aria-live="polite"
      className={cn(
        "min-h-8 shrink-0 cursor-help gap-1.5 px-2 hover:bg-rail-hover data-popup-open:bg-rail-selected",
        "@max-[32rem]/bar:gap-y-0.5 @max-[32rem]/bar:rounded-sm @max-[32rem]/bar:px-1.5 @max-[32rem]/bar:text-micro",
        "@max-[23rem]/bar:px-0.75",
        position === null
          ? "@max-[32rem]/bar:flex-col"
          : "@max-[32rem]/bar:grid @max-[32rem]/bar:grid-cols-2 @max-[32rem]/bar:justify-items-center @max-[32rem]/bar:gap-x-1"
      )}
      data-testid="daemon-recovery-status"
      form="plain"
      role="status"
      size="sm"
      // Focus opens the tooltip, which holds the only line about sending, for keyboard users too.
      tabIndex={0}
      tone="neutral"
    >
      <Spinner
        aria-hidden="true"
        className="size-3.5 justify-self-end text-muted-foreground"
        role={undefined}
      />
      <span className="@max-[32rem]/bar:col-span-2 @max-[32rem]/bar:row-start-1">
        {m.web_core_resuming({}, { locale })}
      </span>
      {position === null ? null : (
        <span className="justify-self-start text-subtle tabular-nums">
          {position}/{total}
        </span>
      )}
    </Pill>
  );
  return (
    <Tooltip
      open={open}
      onOpenChange={(next, details) => {
        // Ignore the compatibility mouseleave after a tap, as HelpTip does.
        if (!next && openedByTouch.current && details.reason === "trigger-hover") {
          details.cancel();
          return;
        }
        if (!next) openedByTouch.current = false;
        setOpen(next);
      }}
    >
      <TooltipTrigger
        closeOnClick={false}
        onPointerDown={event => {
          openedByTouch.current = event.pointerType === "touch";
        }}
        onClick={() => setOpen(true)}
        render={pill}
      />
      <TooltipContent
        align="end"
        className="pointer-events-auto w-72 max-w-[var(--available-width)] flex-col items-stretch gap-2.5 px-3.5 py-3 text-meta font-normal"
        data-testid="daemon-recovery-status-details"
        side="bottom"
      >
        <span className="flex flex-col gap-1">
          <span className="text-small-body font-semibold text-fg-strong">
            {m.web_core_resuming_after_a_restart({}, { locale })}
          </span>
          <span className="text-muted-foreground">
            {m.web_core_you_can_read_your_sessions_now_sending_opens({}, { locale })}
          </span>
        </span>
        {stepIndex === null ? null : <DaemonRecoverySteps current={stepIndex} />}
      </TooltipContent>
    </Tooltip>
  );
}

function DaemonRecoverySteps({ current }: { current: number }) {
  const locale = useLocale();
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
            {step.label(locale)}
          </li>
        );
      })}
    </ol>
  );
}
