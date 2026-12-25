import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { CircleAlert } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import {
  cn,
  Eyebrow,
  MonoId,
  Pill,
  LiveBadge,
  StateGlyph,
  type StateGlyphState,
  Time,
  Timeline,
  TimelineEvent,
  type PillTone,
} from "@compozy/ui";

import type { GoalTurn } from "../../types";

export interface GoalTurnTimelineProps extends Omit<ComponentProps<"section">, "children"> {
  turns: readonly GoalTurn[];
  live?: boolean;
}

const RESULT_TONE: Record<string, PillTone> = {
  completed: "success",
  "invalid-result": "warning",
  failed: "destructive",
  ambiguous: "warning",
};

/** Formats machine result tokens as readable labels without changing their meaning. */
function sentenceCase(value: string, locale = getLocale()): string {
  switch (value) {
    case "completed":
      return m.loops_turn_status_completed({}, { locale });
    case "invalid-result":
      return m.loops_turn_status_invalid_result({}, { locale });
    case "failed":
      return m.loops_turn_status_failed({}, { locale });
    case "ambiguous":
      return m.loops_turn_status_ambiguous({}, { locale });
    case "approved":
      return m.loops_turn_status_approved({}, { locale });
    case "rejected":
      return m.loops_turn_status_rejected({}, { locale });
    case "awaiting_approval":
      return m.loops_turn_status_awaiting_approval({}, { locale });
    case "blocked":
      return m.loops_turn_status_blocked({}, { locale });
    case "error":
      return m.loops_turn_status_error({}, { locale });
    case "timeout":
      return m.loops_turn_status_timeout({}, { locale });
    case "invalid_output":
      return m.loops_turn_status_invalid_output({}, { locale });
    case "end_turn":
      return m.loops_turn_status_end_turn({}, { locale });
    case "max_tokens":
      return m.loops_turn_status_max_tokens({}, { locale });
    case "max_turn_requests":
      return m.loops_turn_status_max_turn_requests({}, { locale });
    case "refusal":
      return m.loops_turn_status_refusal({}, { locale });
    case "cancelled":
      return m.loops_turn_status_cancelled({}, { locale });
    case "pass":
      return m.loops_turn_status_pass({}, { locale });
    case "revise":
      return m.loops_turn_status_revise({}, { locale });
  }
  const normalized = value.replaceAll("_", " ").replaceAll("-", " ");
  return normalized.charAt(0).toUpperCase() + normalized.slice(1);
}

/** Maps reported turn outcomes to semantic tones, retaining neutral styling for unknown outcomes. */
function resultTone(turn: GoalTurn): PillTone {
  return turn.result_status === null ? "brand" : (RESULT_TONE[turn.result_status] ?? "neutral");
}

/**
 * Turn outcome → canonical state glyph: an open turn is running, a completed turn
 * is done, an ambiguous turn waits on a person, and failed or invalid results fail.
 */
function resultGlyph(turn: GoalTurn): StateGlyphState {
  switch (turn.result_status) {
    case null:
      return "running";
    case "completed":
      return "done";
    case "ambiguous":
      return "attention";
    default:
      return "failed";
  }
}

/** Pairs a structural label with its operational value in the turn details. */
function TurnFact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0">
      <dt>
        <Eyebrow className="text-faint">{label}</Eyebrow>
      </dt>
      <dd className="mt-1 min-w-0 text-form-label text-muted-foreground">{children}</dd>
    </div>
  );
}

/** The stream keeps its canonical name in code; the label reads plainly. */
const streamLabelForLocale = (locale = getLocale()): Record<"stdout" | "stderr", string> => ({
  stdout: m.loops_output_3({}, { locale }),
  stderr: m.loops_errors({}, { locale }),
});

/** Renders available judge output streams with bounded scrolling and preserved whitespace. */
function CriterionOutput({ label, value }: { label: "stdout" | "stderr"; value?: string }) {
  const locale = useLocale();

  if (!value) return null;
  return (
    <div className="mt-2 min-w-0">
      <Eyebrow className={label === "stderr" ? "text-destructive" : "text-faint"}>
        {streamLabelForLocale(locale)[label]}
      </Eyebrow>
      <pre
        className={cn(
          "mt-1 max-h-40 overflow-auto rounded-xs px-2 py-1.5 font-mono text-mono-id whitespace-pre-wrap break-words",
          label === "stderr"
            ? "bg-destructive-tint text-destructive"
            : "bg-neutral-tint text-muted-foreground"
        )}
      >
        {value}
      </pre>
    </div>
  );
}

/** Shows judge criteria, their output, and warnings without hiding failed evaluations. */
function GoalTurnDiagnostics({ turn }: { turn: GoalTurn }) {
  const locale = useLocale();

  if (turn.criteria.length === 0 && turn.warnings.length === 0) return null;
  return (
    <div className="mt-3 border-t border-line-soft pt-2.5" data-testid="goal-turn-diagnostics">
      <Eyebrow className="text-faint">{m.loops_judge_diagnostics({}, { locale })}</Eyebrow>
      {turn.criteria.length > 0 ? (
        <ul
          className="mt-1.5 divide-y divide-line-soft"
          aria-label={m.loops_judge_criteria({}, { locale })}
        >
          {turn.criteria.map(criterion => (
            <li key={criterion.id} className="min-w-0 py-2 first:pt-0 last:pb-0">
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <MonoId value={criterion.id} className="max-w-(--width-table-cell-sm) text-fg" />
                <Pill tone="neutral" size="xs">
                  {criterion.type}
                </Pill>
                <Pill tone={criterion.passed ? "success" : "warning"} size="xs">
                  {sentenceCase(criterion.outcome, locale)}
                </Pill>
                {criterion.exit_code !== undefined ? (
                  <span className="font-mono text-mono-id text-subtle">
                    {m.loops_exit({}, { locale })}{" "}
                    {criterion.exit_code === null
                      ? m.loops_not_reported({}, { locale })
                      : criterion.exit_code}
                  </span>
                ) : null}
              </div>
              <CriterionOutput label="stdout" value={criterion.stdout} />
              <CriterionOutput label="stderr" value={criterion.stderr} />
              {criterion.blocking_issues?.length ? (
                <ul
                  className="mt-2 space-y-1"
                  aria-label={m.loops_id_blocking_issues({ id: criterion.id }, { locale })}
                >
                  {criterion.blocking_issues.map(issue => (
                    <li
                      key={issue.id}
                      className="flex min-w-0 gap-2 text-form-label text-muted-foreground"
                    >
                      <MonoId value={issue.id} className="shrink-0 text-warning" />
                      <span className="min-w-0 text-pretty">{issue.note}</span>
                    </li>
                  ))}
                </ul>
              ) : null}
              {criterion.warnings?.length ? (
                <ul
                  className="mt-2 space-y-1"
                  aria-label={m.loops_id_warnings({ id: criterion.id }, { locale })}
                >
                  {criterion.warnings.map(warning => (
                    <li key={`${warning.code}:${warning.message}`} className="text-form-label">
                      <MonoId value={warning.code} className="mr-2 text-warning" />
                      <span className="text-muted-foreground">{warning.message}</span>
                    </li>
                  ))}
                </ul>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {turn.warnings.length > 0 ? (
        <ul
          className="mt-2 space-y-1 border-t border-line-soft pt-2"
          aria-label={m.loops_judge_warnings({}, { locale })}
        >
          {turn.warnings.map(warning => (
            <li key={`${warning.code}:${warning.message}`} className="text-form-label">
              <MonoId value={warning.code} className="mr-2 text-warning" />
              <span className="text-muted-foreground">{warning.message}</span>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

/** Presents one historical Goal turn with its outcome, blockers, evidence, and usage. */
function GoalTurnRow({ turn }: { turn: GoalTurn }) {
  const locale = useLocale();

  const tone = resultTone(turn);
  const resultLabel = turn.result_status
    ? sentenceCase(turn.result_status, locale)
    : m.loops_in_progress({}, { locale });
  const verdictLabel = turn.verdict_outcome
    ? sentenceCase(turn.verdict_outcome, locale)
    : m.loops_not_evaluated({}, { locale });
  const stopReasonLabel = turn.stop_reason
    ? sentenceCase(turn.stop_reason, locale)
    : m.loops_not_reported_2({}, { locale });

  return (
    <TimelineEvent
      tone={tone}
      title={m.loops_turn_turn({ turn: turn.turn }, { locale })}
      time={<Time iso={turn.ended_at ?? turn.started_at} />}
      meta={
        <>
          <span
            className="inline-flex items-center gap-1.5 text-eyebrow text-fg-2"
            data-testid={`goal-turn-result-${turn.seq}`}
          >
            <StateGlyph size="sm" state={resultGlyph(turn)} />
            {resultLabel}
          </span>
          <span className="font-mono text-mono-id text-faint">
            {m.loops_seq({}, { locale })} {turn.seq}
          </span>
          <span className="font-mono text-mono-id text-faint">
            {m.loops_generation({}, { locale })} {turn.generation} {m.loops_item_2({}, { locale })}{" "}
            {turn.item_index}
          </span>
        </>
      }
      className="pb-1"
      data-turn-seq={turn.seq}
      data-result-status={turn.result_status ?? "open"}
    >
      <dl className="mt-1.5 grid gap-3 border-t border-line-soft pt-2.5 @lg/turns:grid-cols-3">
        <TurnFact label={m.loops_stop_reason({}, { locale })}>
          <span className={turn.stop_reason ? "text-fg" : "text-faint"}>{stopReasonLabel}</span>
        </TurnFact>
        <TurnFact label={m.loops_verdict({}, { locale })}>
          <span className={turn.verdict_outcome ? "text-fg" : "text-faint"}>{verdictLabel}</span>
        </TurnFact>
        <TurnFact label={m.loops_session({}, { locale })}>
          <Link
            className="inline-flex min-h-6 min-w-0 max-w-full items-center rounded-xs hover:text-fg-strong focus-visible:outline-none focus-visible:shadow-focus-ring"
            data-testid={`goal-turn-session-link-${turn.seq}`}
            params={{ id: turn.session_id }}
            to="/session/$id"
          >
            <MonoId value={turn.session_id} className="max-w-full text-fg" />
          </Link>
        </TurnFact>
      </dl>

      {turn.blocking_issues.length > 0 ? (
        <div className="mt-3 rounded-sm bg-warning-tint px-2.5 py-2.5">
          <div className="flex items-center gap-2 text-warning">
            <CircleAlert className="size-3.5" aria-hidden="true" />
            <Eyebrow className="text-warning">{m.loops_blocking_issues({}, { locale })}</Eyebrow>
          </div>
          <ul
            className="mt-1.5 divide-y divide-line-soft"
            aria-label={m.loops_blocking_issues({}, { locale })}
          >
            {turn.blocking_issues.map(issue => (
              <li
                key={issue.id}
                className="flex min-w-0 gap-2 py-1.5 text-form-label first:pt-0 last:pb-0"
              >
                <MonoId value={issue.id} className="shrink-0 text-warning" />
                <span className="min-w-0 text-pretty wrap-anywhere text-muted-foreground">
                  {issue.note}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      <GoalTurnDiagnostics turn={turn} />

      <div className="mt-2.5 flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 border-t border-line-soft pt-2 text-form-hint text-subtle">
        {turn.evidence_ref ? (
          <span className="inline-flex min-w-0 items-center gap-1.5">
            <Eyebrow>{m.loops_evidence({}, { locale })}</Eyebrow>
            <MonoId value={turn.evidence_ref} className="max-w-(--width-table-cell-sm) text-info" />
          </span>
        ) : (
          <span className="text-faint">{m.loops_no_evidence_reference({}, { locale })}</span>
        )}
        {turn.reason_code ? (
          <span className="inline-flex min-w-0 items-center gap-1.5">
            <Eyebrow>{m.loops_cause({}, { locale })}</Eyebrow>
            <MonoId
              value={turn.reason_code}
              className="max-w-(--width-table-cell-sm) text-warning"
            />
          </span>
        ) : null}
        <span className="ml-auto font-mono text-mono-id tabular-nums text-faint">
          {turn.tokens_used === null
            ? m.loops_tokens_not_reported({}, { locale })
            : turn.tokens_used === 1
              ? m.loops_one_token({}, { locale })
              : m.loops_value_tokens(
                  { value: turn.tokens_used.toLocaleString(locale) },
                  { locale }
                )}
        </span>
      </div>
    </TimelineEvent>
  );
}

/** Run-wide Goal turn audit, preserving sequence order and every nullable outcome. */
export function GoalTurnTimeline({
  turns,
  live = false,
  className,
  ...props
}: GoalTurnTimelineProps) {
  const locale = useLocale();

  return (
    <section
      aria-label={m.loops_goal_turn_timeline({}, { locale })}
      data-live={live ? "true" : "false"}
      className={cn("@container/turns min-w-0 border-t border-line-soft pt-3", className)}
      {...props}
    >
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <Eyebrow className="text-faint">{m.loops_goal_turns({}, { locale })}</Eyebrow>
        {live ? (
          <LiveBadge label={m.loops_live({}, { locale })} />
        ) : (
          <Pill tone="neutral" size="xs">
            {m.loops_audit({}, { locale })}
          </Pill>
        )}
        <span className="font-mono text-mono-id tabular-nums text-subtle">
          {turns.length}{" "}
          {turns.length === 1 ? m.loops_turn({}, { locale }) : m.loops_turns({}, { locale })}
        </span>
      </div>
      {turns.length > 0 ? (
        <Timeline ariaLabel={m.loops_goal_turns_in_run_sequence_order({}, { locale })}>
          {turns.map(turn => (
            <GoalTurnRow key={turn.seq} turn={turn} />
          ))}
        </Timeline>
      ) : (
        <p className="rounded-sm bg-neutral-tint px-3 py-2.5 text-form-label text-muted-foreground">
          {m.loops_no_goal_turns_yet_the_first_turn_appears({}, { locale })}
        </p>
      )}
    </section>
  );
}
