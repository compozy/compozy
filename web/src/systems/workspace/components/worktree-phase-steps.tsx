import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/workspace";
import { StateGlyph, cn, type StateGlyphState } from "@compozy/ui";

import type {
  WorktreeExitProgressPhase,
  WorktreeExitPhaseState,
} from "../lib/worktree-exit-progress";
import type { WorktreeExitPhase } from "../lib/worktree-events";

interface WorktreePhaseStepsProps {
  phases: readonly WorktreeExitProgressPhase[];
}

/** Present tense while a phase runs, past tense once it has. */
const PHASE_LABEL = (
  locale: Locale
): Record<WorktreeExitPhase, { active: string; done: string }> => ({
  commit: {
    get active() {
      return m.workspace_committing_9({}, { locale });
    },
    get done() {
      return m.workspace_committed({}, { locale });
    },
  },
  push: {
    get active() {
      return m.workspace_pushing({}, { locale });
    },
    get done() {
      return m.workspace_pushed({}, { locale });
    },
  },
  pr: {
    get active() {
      return m.workspace_opening_pull_request({}, { locale });
    },
    get done() {
      return m.workspace_opened_pull_request({}, { locale });
    },
  },
});

const STAGE: Record<WorktreeExitPhaseState, string> = {
  pending: "pending",
  running: "active",
  completed: "done",
  skipped: "skip",
  failed: "fail",
};

const PHASE_GLYPH: Record<WorktreeExitPhaseState, StateGlyphState> = {
  pending: "queued",
  running: "running",
  completed: "done",
  skipped: "stopped",
  failed: "failed",
};

/**
 * The phases of an exit action, announced up front.
 *
 * Every phase the daemon declared is listed from the first frame, so the
 * operator sees the whole sequence rather than discovering it one step at a
 * time. A phase that did no work says why in the daemon's own words.
 */
export function WorktreePhaseSteps({ phases }: WorktreePhaseStepsProps) {
  const locale = useLocale();

  return (
    <ol className="flex flex-col gap-1" data-slot="worktree-phase-steps">
      {phases.map(phase => {
        const label = PHASE_LABEL(locale)[phase.phase];
        const done = phase.state === "completed" || phase.state === "skipped";
        return (
          <li
            className={cn(
              "flex flex-wrap items-center gap-x-2 gap-y-0.5 text-form-hint text-muted-foreground",
              phase.state === "pending" && "text-faint",
              phase.state === "failed" && "text-destructive",
              phase.state === "completed" && "text-fg"
            )}
            data-phase={phase.phase}
            data-slot="worktree-phase-step"
            data-stage={STAGE[phase.state]}
            key={phase.phase}
          >
            <StateGlyph state={PHASE_GLYPH[phase.state]} size="sm" />
            <span>{done ? label.done : label.active}</span>
            {phase.reason ? (
              <span className="text-subtle" data-slot="worktree-phase-reason">
                {phase.reason}
              </span>
            ) : null}
          </li>
        );
      })}
    </ol>
  );
}
