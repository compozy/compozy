import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight, CircleSlash } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Empty,
  Pill,
  PropertyRow,
  SkeletonRegion,
  SkeletonRows,
  Time,
  formatDuration,
} from "@compozy/ui";

import {
  executionFailureWords,
  type LoopExecutionDisplayStatus,
} from "../../../lib/loop-execution-view";
import { formatTokenCount } from "../../../lib/loop-runs-view";
import type { LoopExecution } from "../../../types";

export function AttemptOutcome({
  execution,
  displayStatus,
  replacedBy,
  onSelect,
}: {
  execution: LoopExecution;
  displayStatus: LoopExecutionDisplayStatus;
  replacedBy?: { id: string; attempt: number };
  onSelect: (executionId: string) => void;
}) {
  const locale = useLocale();

  if (displayStatus === "failed") {
    return (
      <Alert data-testid="loop-execution-outcome" variant="destructive">
        <AlertTitle>
          {m.loops_failed_3({}, { locale })}{" "}
          {executionFailureWords(execution.failure_kind, locale) ??
            m.loops_no_reason_recorded({}, { locale })}
        </AlertTitle>
        {execution.error ? (
          <AlertDescription>
            <span className="font-mono text-mono-id whitespace-pre-wrap">{execution.error}</span>
          </AlertDescription>
        ) : null}
      </Alert>
    );
  }
  if (displayStatus === "canceled") {
    return (
      <Alert data-testid="loop-execution-outcome" variant="neutral">
        <AlertTitle>{m.loops_canceled_before_it_finished({}, { locale })}</AlertTitle>
        {execution.error ? <AlertDescription>{execution.error}</AlertDescription> : null}
      </Alert>
    );
  }
  if (displayStatus === "superseded") {
    return (
      <Alert data-testid="loop-execution-outcome" variant="neutral">
        <AlertTitle>{m.loops_replaced_by_a_newer_attempt({}, { locale })}</AlertTitle>
        {replacedBy ? (
          <AlertDescription>
            <button
              className="underline underline-offset-2 hover:text-fg-strong"
              data-testid="loop-execution-go-to-replacement"
              onClick={() => onSelect(replacedBy.id)}
              type="button"
            >
              {m.loops_go_to_attempt({}, { locale })} {replacedBy.attempt}
            </button>
          </AlertDescription>
        ) : null}
      </Alert>
    );
  }
  return null;
}

function computeAttemptDurationMs(execution: LoopExecution, nowMs: number): number | null {
  if (!execution.started_at) return null;
  const start = Date.parse(execution.started_at);
  const end = execution.ended_at ? Date.parse(execution.ended_at) : nowMs;
  const delta = end - start;
  return Number.isFinite(delta) ? Math.max(0, delta) : null;
}

function AttemptSessionRow({
  sessionId,
  sessionGone,
}: {
  sessionId: string;
  sessionGone: boolean;
}) {
  const locale = useLocale();

  return (
    <PropertyRow label={m.loops_session({}, { locale })}>
      {sessionGone ? (
        <Pill data-testid="loop-execution-session-gone" tone="neutral">
          <CircleSlash aria-hidden="true" className="size-3" />
          {m.loops_session_no_longer_available({}, { locale })}
        </Pill>
      ) : (
        <Link
          className="inline-flex items-center gap-1 text-form-label text-subtle hover:text-fg-strong"
          data-testid="loop-execution-session-link"
          params={{ id: sessionId }}
          to="/session/$id"
        >
          {m.loops_open_session({}, { locale })}
          <ArrowUpRight aria-hidden="true" className="size-3" />
        </Link>
      )}
    </PropertyRow>
  );
}

export function AttemptFacts({
  execution,
  sessionGone,
  nowMs,
}: {
  execution: LoopExecution;
  sessionGone: boolean;
  nowMs: number;
}) {
  const locale = useLocale();

  const sessionId = execution.session_id?.trim() || null;
  const durationMs = computeAttemptDurationMs(execution, nowMs);
  const ended = Boolean(execution.ended_at);

  return (
    <div className="flex flex-col" data-testid="loop-execution-facts">
      {sessionId !== null ? (
        <AttemptSessionRow sessionGone={sessionGone} sessionId={sessionId} />
      ) : null}
      {execution.started_at ? (
        <PropertyRow label={m.loops_started({}, { locale })} mono>
          <Time iso={execution.started_at} />
        </PropertyRow>
      ) : (
        <PropertyRow label={m.loops_waiting_since({}, { locale })} mono>
          <Time iso={execution.queued_at} />
        </PropertyRow>
      )}
      {execution.ended_at ? (
        <PropertyRow label={m.loops_ended({}, { locale })} mono>
          <Time iso={execution.ended_at} />
        </PropertyRow>
      ) : null}
      {durationMs !== null ? (
        <PropertyRow
          label={ended ? m.loops_took({}, { locale }) : m.loops_running_for({}, { locale })}
          mono
        >
          {formatDuration(durationMs)}
        </PropertyRow>
      ) : null}
      {execution.started_at ? (
        <PropertyRow
          label={ended ? m.loops_tokens({}, { locale }) : m.loops_tokens_so_far({}, { locale })}
          mono
        >
          {formatTokenCount(execution.tokens_used, locale)}
        </PropertyRow>
      ) : null}
    </div>
  );
}

export function ExecutionDetailFallback({
  detailPending,
  detailError,
  detailUnconfirmed = false,
  onRetryDetail,
}: {
  detailPending: boolean;
  detailError: boolean;
  detailUnconfirmed?: boolean;
  onRetryDetail?: () => void;
}) {
  const locale = useLocale();

  if (detailPending) {
    return (
      <SkeletonRegion
        className="flex min-h-0 flex-1 flex-col p-5"
        label={m.loops_loading_attempt({}, { locale })}
      >
        <SkeletonRows count={5} />
      </SkeletonRegion>
    );
  }
  if (detailError) {
    return (
      <div className="p-5">
        <Alert data-testid="loop-execution-detail-error" variant="neutral">
          <AlertTitle>{m.loops_couldnt_load_this_attempt({}, { locale })}</AlertTitle>
          {onRetryDetail ? (
            <AlertDescription>
              <Button
                data-testid="loop-execution-detail-retry"
                onClick={onRetryDetail}
                size="sm"
                type="button"
                variant="outline"
              >
                {m.loops_try_again({}, { locale })}
              </Button>
            </AlertDescription>
          ) : null}
        </Alert>
      </div>
    );
  }
  if (detailUnconfirmed) {
    return (
      <div className="p-5">
        <Alert data-testid="loop-execution-unconfirmed" variant="neutral">
          <AlertTitle>
            {m.loops_couldnt_confirm_this_attempt_for_this_step({}, { locale })}
          </AlertTitle>
          <AlertDescription>
            {m.loops_this_execution_record_is_missing_step_item_or({}, { locale })}
          </AlertDescription>
        </Alert>
      </div>
    );
  }
  return <Empty title={m.loops_this_attempt_is_no_longer_available({}, { locale })} />;
}
