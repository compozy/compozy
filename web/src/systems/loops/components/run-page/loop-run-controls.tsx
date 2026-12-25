import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Ban, Pause, Play } from "@compozy/ui/icons";

import { cn, TopbarAction } from "@compozy/ui";

import { type LoopRunVerb, loopRunVerbs } from "../../lib/loop-node-controls";

interface LoopRunControlsProps extends React.ComponentProps<"div"> {
  status?: string | null;
  pauseRequested?: boolean;
  /**
   * The one run verb currently in flight. Only one can be — the daemon settles
   * each before the next is offerable — so this is a single value rather than a
   * row of independent booleans that could describe an impossible state.
   */
  pendingVerb?: LoopRunVerb;
  onPause: () => void;
  onResume: () => void;
  onCancel: () => void;
}

export function LoopRunControls({
  status,
  pauseRequested,
  pendingVerb,
  onPause,
  onResume,
  onCancel,
  className,
  ...props
}: LoopRunControlsProps) {
  const locale = useLocale();

  const verbs = loopRunVerbs(status, Boolean(pauseRequested));
  if (verbs.length === 0) return null;
  const pausing = status === "running" && Boolean(pauseRequested);
  return (
    <div
      className={cn("flex items-center gap-2", className)}
      data-testid="loop-run-controls"
      {...props}
    >
      {verbs.includes("pause") ? (
        <TopbarAction
          type="button"
          variant="secondary"
          data-testid="loop-run-pause"
          disabled={pendingVerb === "pause"}
          icon={<Pause aria-hidden="true" />}
          label={m.loops_pause_2({}, { locale })}
          onClick={onPause}
        />
      ) : null}
      {/* A requested pause has committed but not yet landed at the generation
          boundary; the daemon still reports `running`, so say so rather than
          offering a verb it would now reject. */}
      {pausing ? (
        <TopbarAction
          type="button"
          variant="secondary"
          data-testid="loop-run-pausing"
          disabled
          icon={<Pause aria-hidden="true" />}
          label={m.loops_pausing({}, { locale })}
        />
      ) : null}
      {verbs.includes("resume") ? (
        <TopbarAction
          type="button"
          variant="secondary"
          data-testid="loop-run-resume"
          disabled={pendingVerb === "resume"}
          icon={<Play aria-hidden="true" />}
          label={m.loops_resume({}, { locale })}
          onClick={onResume}
        />
      ) : null}
      {verbs.includes("cancel") ? (
        <TopbarAction
          type="button"
          variant="destructive"
          data-testid="loop-run-cancel"
          disabled={pendingVerb === "cancel"}
          icon={<Ban aria-hidden="true" />}
          label={m.loops_cancel_run({}, { locale })}
          onClick={onCancel}
        />
      ) : null}
    </div>
  );
}
