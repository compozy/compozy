import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { ArrowDown, Ban, Play } from "@compozy/ui/icons";

import { Button, Eyebrow, StateGlyph } from "@compozy/ui";

import type { LoopRunRecord } from "../../types";
import { LOOP_NEEDS_YOU_ANCHOR_ID } from "./loop-run-briefing-constants";

interface LoopUpgradePauseBannerProps {
  run: Pick<LoopRunRecord, "status" | "pause_reason" | "pause_requested">;
  quarantinedCount: number;
  pendingRunVerb?: "pause" | "resume" | "cancel";
  onResume?: () => void;
  onCancel?: () => void;
}

function focusNeedsYou(): void {
  const region = document.getElementById(LOOP_NEEDS_YOU_ANCHOR_ID);
  if (!region) return;
  region.scrollIntoView({ behavior: "smooth", block: "center" });
  region.focus({ preventScroll: true });
}

/**
 * S9 banner shown when a Loop run is pausing or paused with `pause_reason === "upgrade_quarantine"`.
 * Explains that an in-progress step could not be resumed automatically, explicitly states that
 * resuming does not rerun the unknown step, and offers Resume and Cancel controls.
 */
export function LoopUpgradePauseBanner({
  run,
  quarantinedCount,
  pendingRunVerb,
  onResume,
  onCancel,
}: LoopUpgradePauseBannerProps) {
  const locale = useLocale();

  if (run.pause_reason !== "upgrade_quarantine") return null;
  const isPausing = run.status === "running" && run.pause_requested;
  const isPaused = run.status === "paused";
  if (!isPausing && !isPaused) return null;

  const isBusy = pendingRunVerb !== undefined;

  return (
    <section
      aria-label={m.loops_run_paused_during_upgrade({}, { locale })}
      className="flex items-start gap-3 rounded-lg border border-warning/30 bg-warning-tint px-4 py-4"
      data-state={isPaused ? "paused" : "pausing"}
      data-testid="loop-upgrade-pause-banner"
    >
      <StateGlyph className="mt-1" state="attention" />
      <div className="min-w-0 flex-1">
        <Eyebrow className="text-warning">
          {isPaused
            ? m.loops_paused_by_upgrade({}, { locale })
            : m.loops_pausing_after_upgrade({}, { locale })}
        </Eyebrow>
        <h2 className="mt-0.5 text-item-title font-medium tracking-tight text-fg-strong">
          {isPaused
            ? m.loops_this_run_paused_at_a_safe_boundary_during({}, { locale })
            : m.loops_this_run_is_pausing_at_the_next_boundary({}, { locale })}
        </h2>
        <p className="mt-1 max-w-[68ch] text-small-body leading-relaxed text-muted-foreground">
          {isPaused
            ? m.loops_an_in_progress_step_couldnt_be_resumed_automatically_2({}, { locale })
            : m.loops_an_in_progress_step_couldnt_be_resumed_automatically({}, { locale })}
        </p>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          {isPaused && onResume ? (
            <Button
              data-testid="loop-upgrade-pause-resume"
              disabled={isBusy}
              onClick={onResume}
              size="sm"
              type="button"
              variant="primary"
            >
              <Play aria-hidden="true" className="size-3.5" />
              {m.loops_resume({}, { locale })}
            </Button>
          ) : null}
          {onCancel ? (
            <Button
              data-testid="loop-upgrade-pause-cancel"
              disabled={isBusy}
              onClick={onCancel}
              size="sm"
              type="button"
              variant="secondary"
            >
              <Ban aria-hidden="true" className="size-3.5" />
              {m.loops_cancel_2({}, { locale })}
            </Button>
          ) : null}
          {quarantinedCount > 0 ? (
            <Button
              data-testid="loop-upgrade-pause-review"
              onClick={focusNeedsYou}
              size="sm"
              type="button"
              variant="ghost"
            >
              <ArrowDown aria-hidden="true" className="size-3.5" />
              {quarantinedCount === 1
                ? m.loops_review_the_step_needing_a_decision({}, { locale })
                : m.loops_review_quarantinedcount_steps_needing_a_decision(
                    { quarantinedCount },
                    { locale }
                  )}
            </Button>
          ) : null}
        </div>
      </div>
    </section>
  );
}
