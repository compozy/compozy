import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { FilePenLine, RefreshCw } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import { Button } from "@compozy/ui";

import { useWindowBindingSearch } from "@/systems/workspace";

import { GoalVerificationSessions } from "./goal-verification-sessions";

import type { GoalComposerAffordance, SessionGoalSnapshot } from "./goal-status-types";

function clampRatio(value: number): number {
  return Math.max(0, Math.min(1, value));
}

function formatPercent(value: number): string {
  return `${Math.round(clampRatio(value) * 100)}%`;
}

const runStatusLabels: Record<
  SessionGoalSnapshot["run_status"],
  typeof m.session_inspector_failed
> = {
  queued: m.session_inspector_run_queued,
  running: m.session_inspector_run_running,
  watching: m.session_inspector_run_watching,
  "needs-approval": m.session_inspector_needs_approval,
  paused: m.session_inspector_paused,
  done: m.session_inspector_run_done,
  "no-op": m.session_inspector_run_no_op,
  blocked: m.session_inspector_run_blocked,
  failed: m.session_inspector_failed,
  exhausted: m.session_inspector_run_exhausted,
  stalled: m.session_inspector_run_stalled,
  canceled: m.session_inspector_run_canceled,
};

type LastVerdict = NonNullable<SessionGoalSnapshot["last_verdict"]>;

const verdictLabels: Record<LastVerdict["outcome"], typeof m.session_inspector_failed> = {
  approved: m.session_inspector_verdict_approved,
  rejected: m.session_inspector_verdict_rejected,
  awaiting_approval: m.session_inspector_verdict_awaiting_approval,
  blocked: m.session_inspector_blocked,
  error: m.session_inspector_verdict_error,
  timeout: m.session_inspector_verdict_timeout,
  invalid_output: m.session_inspector_verdict_invalid_output,
};

function prefillCommand(affordance: GoalComposerAffordance): string {
  if (affordance.kind === "replace") {
    return `/goal replace ${affordance.expectedRunId} ${affordance.objective}`;
  }
  return `/goal ${affordance.expandedObjective}`;
}

/** Displays one expanded Goal field, allowing long values to wrap within the strip. */
function StripRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex gap-2.5 text-transcript-body leading-normal @max-[20rem]/goal:flex-col @max-[20rem]/goal:gap-0.5">
      <span className="w-20 shrink-0 pt-px text-transcript-caption text-subtle @max-[20rem]/goal:w-auto">
        {label}
      </span>
      <span className="min-w-0 whitespace-pre-wrap text-muted-foreground [overflow-wrap:anywhere]">
        {children}
      </span>
    </div>
  );
}

function ContextRow({ context }: { context: SessionGoalSnapshot["context"] }) {
  const locale = useLocale();

  if (context.state === "pending") {
    return (
      <StripRow label={m.session_inspector_context({}, { locale })}>
        {m.session_inspector_waiting_for_a_newer_usage_report({}, { locale })}
      </StripRow>
    );
  }
  if (context.state === "unknown") {
    return (
      <StripRow label={m.session_inspector_context({}, { locale })}>
        {context.diagnostic
          ? m.session_inspector_context_usage_could_not_be_read({}, { locale })
          : m.session_inspector_this_agent_has_not_reported_context_usage({}, { locale })}
      </StripRow>
    );
  }
  const threshold =
    context.nudge_ratio === 0
      ? m.session_inspector_nudge_disabled({}, { locale })
      : m.session_inspector_nudge_at_value(
          { value: formatPercent(context.nudge_ratio) },
          { locale }
        );
  const ratioLabel =
    context.ratio !== null
      ? m.session_inspector_value_used({ value: formatPercent(context.ratio) }, { locale })
      : m.session_inspector_usage_known({}, { locale });
  return (
    <StripRow label={m.session_inspector_context({}, { locale })}>
      <span className="font-mono text-badge text-subtle tabular-nums">
        {context.used !== null && context.size !== null
          ? m.session_inspector_token_usage(
              {
                used: context.used.toLocaleString(locale),
                size: context.size.toLocaleString(locale),
                threshold,
              },
              { locale }
            )
          : `${ratioLabel} · ${threshold}`}
      </span>
    </StripRow>
  );
}

function LastVerdictRow({ verdict }: { verdict: LastVerdict }) {
  const locale = useLocale();
  const outcome = verdictLabels[verdict.outcome]?.({}, { locale }) ?? verdict.outcome;
  const count = verdict.blocking_issues.length.toLocaleString(locale);

  return (
    <StripRow label={m.session_inspector_last_verdict({}, { locale })}>
      {verdict.blocking_issues.length === 1
        ? m.session_inspector_verdict_one({ outcome, count }, { locale })
        : m.session_inspector_verdict_other({ outcome, count }, { locale })}
      {verdict.evidence_ref ? (
        <>
          {" "}
          <span className="font-mono text-badge text-subtle">{verdict.evidence_ref}</span>
        </>
      ) : null}
    </StripRow>
  );
}

function MovedSessionRow({ sessionId }: { sessionId: string }) {
  const locale = useLocale();

  return (
    <StripRow label={m.session_inspector_session({}, { locale })}>
      {m.session_inspector_goal_work_moved_to_a_new_active_session({}, { locale })}{" "}
      <Link
        to="/session/$id"
        params={{ id: sessionId }}
        data-testid="goal-strip-active-session"
        className="rounded-xs text-info underline-offset-2 transition-colors hover:underline focus-visible:underline focus-visible:shadow-focus-ring focus-visible:outline-none"
      >
        {m.session_inspector_active_session({}, { locale })}
      </Link>
    </StripRow>
  );
}

function PrefillActionRow({
  affordance,
  onPrefillComposer,
}: {
  affordance: GoalComposerAffordance;
  onPrefillComposer: (text: string) => void;
}) {
  const locale = useLocale();

  const replace = affordance.kind === "replace";
  const Icon = replace ? RefreshCw : FilePenLine;
  return (
    <StripRow label={m.session_inspector_actions({}, { locale })}>
      <Button
        type="button"
        variant="ghost"
        size="xs"
        data-testid="goal-strip-prefill"
        onClick={() => onPrefillComposer(prefillCommand(affordance))}
        className="-ml-2 text-muted-foreground"
      >
        <Icon aria-hidden="true" className="size-3 text-subtle" />
        {replace
          ? m.session_inspector_draft_replacement({}, { locale })
          : m.session_inspector_draft_goal_command({}, { locale })}
      </Button>
    </StripRow>
  );
}

export interface SessionGoalStripBodyProps {
  id?: string;
  snapshot: SessionGoalSnapshot;
  moved: boolean;
  composerAffordance?: GoalComposerAffordance;
  onPrefillComposer?: (text: string) => void;
}

/** The expanded strip: the goal's fields as key/value rows plus the staging action. */
export function SessionGoalStripBody({
  id,
  snapshot,
  moved,
  composerAffordance,
  onPrefillComposer,
}: SessionGoalStripBodyProps) {
  const locale = useLocale();

  // The Goal run lives with its session: a bound session window opens it bound the same way.
  const bindingSearch = useWindowBindingSearch();
  const status = runStatusLabels[snapshot.run_status]?.({}, { locale }) ?? snapshot.run_status;
  return (
    <div
      id={id}
      data-testid="goal-strip-body"
      className="@container/goal flex flex-col gap-1.5 px-1 pt-1.5 pb-0.5"
    >
      {/* The line truncates the objective; the body is where it reads in full. */}
      <StripRow label={m.session_inspector_objective({}, { locale })}>
        {snapshot.objective}
      </StripRow>
      {snapshot.contract_summary ? (
        <StripRow label={m.session_inspector_contract({}, { locale })}>
          {snapshot.contract_summary}
        </StripRow>
      ) : null}
      <StripRow label={m.session_inspector_run({}, { locale })}>
        <Link
          to="/loop-runs/$runId"
          params={{ runId: snapshot.run_id }}
          search={bindingSearch}
          hash={`node-${snapshot.node_id}`}
          className="rounded-xs text-info underline-offset-2 transition-colors hover:underline focus-visible:underline focus-visible:shadow-focus-ring focus-visible:outline-none"
        >
          {m.session_inspector_open_run({}, { locale })}
        </Link>{" "}
        ·{" "}
        {snapshot.live
          ? m.session_inspector_run_live({ status }, { locale })
          : m.session_inspector_run_settled({ status }, { locale })}
      </StripRow>
      <ContextRow context={snapshot.context} />
      {snapshot.last_verdict ? <LastVerdictRow verdict={snapshot.last_verdict} /> : null}
      <StripRow label={m.session_inspector_audit({}, { locale })}>
        <GoalVerificationSessions sessionId={snapshot.bound_session_id} />
      </StripRow>
      {moved ? <MovedSessionRow sessionId={snapshot.bound_session_id} /> : null}
      {composerAffordance !== undefined && onPrefillComposer !== undefined ? (
        <PrefillActionRow affordance={composerAffordance} onPrefillComposer={onPrefillComposer} />
      ) : null}
    </div>
  );
}
