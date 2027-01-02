/**
 * The linked Goal above the main chat. Same layout and the same controls as `SessionGoalStrip`,
 * whose details reach the data layer and so cannot load in a draft; the new part is the second
 * line, which says where the Goal runs and opens its conversation.
 */
import { ArrowUpRight } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Eyebrow, Pill, Spinner, type PillTone } from "@compozy/ui";

import type { SessionGoalSnapshot } from "@/systems/session/components/goal/goal-status-types";
import { SessionGoalControls } from "@/systems/session/components/goal/session-goal-controls";

import { COMPANION_COPY } from "./companion-copy";
import { useDraftCopy } from "./hooks/use-draft-copy";

export type GoalPhase = "starting" | "working" | "approval" | "paused" | "stopped";

function snapshot(phase: GoalPhase, objective: string): SessionGoalSnapshot {
  const run = {
    starting: "queued",
    working: "running",
    approval: "needs-approval",
    paused: "paused",
    stopped: "canceled",
  } as const;
  return {
    bound_session_id: "sess-goal-copy",
    origin_session_id: "sess-main-assistant",
    cause: null,
    context: { state: "unknown", nudge_ratio: 0.7, ratio: null, size: null, used: null },
    contract_summary: "",
    last_verdict: null,
    live: phase !== "stopped",
    node_id: "copy-3",
    objective,
    run_id: "run-copy",
    run_status: run[phase],
    status: phase === "paused" ? "paused" : "active",
    turn_limit: 20,
    turns_used: 6,
  } as unknown as SessionGoalSnapshot;
}

export function LinkedGoalStrip({
  initial,
  limited = false,
}: {
  initial: GoalPhase;
  /** The agent reached its daily limit, so the Goal cannot resume today. */
  limited?: boolean;
}) {
  const t = useDraftCopy(COMPANION_COPY);
  const [phase, setPhase] = useState(initial);
  const view: Record<GoalPhase, { label: string; tone: PillTone }> = {
    starting: { label: t.goalStarting, tone: "neutral" },
    working: { label: t.goalWorking, tone: "brand" },
    approval: { label: t.goalApproval, tone: "warning" },
    paused: { label: t.goalPaused, tone: "warning" },
    stopped: { label: t.goalStopped, tone: "neutral" },
  };
  return (
    <div className="shrink-0 border-b border-line bg-card">
      <section
        aria-label={t.goal}
        className="mx-auto flex w-full max-w-3xl min-w-0 flex-col gap-1.5 px-6 py-3"
      >
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
          <div className="flex min-w-0 items-center gap-3">
            <Eyebrow className="shrink-0 text-subtle">{t.goal}</Eyebrow>
            <Pill aria-live="polite" form="plain" tone={view[phase].tone}>
              {phase === "starting" ? <Spinner className="size-3" /> : <Pill.Dot />}
              {view[phase].label}
            </Pill>
          </div>
          {phase === "starting" ? null : (
            <SessionGoalControls
              continuationDisabledReason={limited ? t.limitTitle : undefined}
              onApprove={() => setPhase("working")}
              onClear={() => undefined}
              onPause={() => setPhase("paused")}
              onResume={() => setPhase("working")}
              onStop={() => setPhase("stopped")}
              snapshot={snapshot(phase, t.goalObjective)}
            />
          )}
        </div>
        <p className="text-small-body text-pretty text-fg">{t.goalObjective}</p>
        {phase === "approval" ? (
          <p className="text-small-body text-pretty text-fg-2">{t.goalAsk}</p>
        ) : null}
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-meta text-muted-foreground">
          <span className="min-w-0">
            {phase === "starting"
              ? t.goalPreparing
              : limited
                ? t.goalLimited
                : `${t.goalTurns} · ${t.goalPlace}`}
          </span>
          {phase === "starting" ? null : (
            <Button className="-me-1 max-sm:-ms-2" size="xs" type="button" variant="quiet">
              {t.goalOpen}
              <ArrowUpRight aria-hidden="true" className="size-3" />
            </Button>
          )}
        </div>
      </section>
    </div>
  );
}
