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
  if (displayStatus === "failed") {
    return (
      <Alert data-testid="loop-execution-outcome" variant="destructive">
        <AlertTitle>
          Failed: {executionFailureWords(execution.failure_kind) ?? "no reason recorded"}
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
        <AlertTitle>Canceled before it finished</AlertTitle>
        {execution.error ? <AlertDescription>{execution.error}</AlertDescription> : null}
      </Alert>
    );
  }
  if (displayStatus === "superseded") {
    return (
      <Alert data-testid="loop-execution-outcome" variant="neutral">
        <AlertTitle>Replaced by a newer attempt</AlertTitle>
        {replacedBy ? (
          <AlertDescription>
            <button
              className="underline underline-offset-2 hover:text-fg-strong"
              data-testid="loop-execution-go-to-replacement"
              onClick={() => onSelect(replacedBy.id)}
              type="button"
            >
              Go to attempt {replacedBy.attempt}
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
  return (
    <PropertyRow label="Session">
      {sessionGone ? (
        <Pill data-testid="loop-execution-session-gone" tone="neutral">
          <CircleSlash aria-hidden="true" className="size-3" />
          Session no longer available
        </Pill>
      ) : (
        <Link
          className="inline-flex items-center gap-1 text-form-label text-subtle hover:text-fg-strong"
          data-testid="loop-execution-session-link"
          params={{ id: sessionId }}
          to="/session/$id"
        >
          Open session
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
  const sessionId = execution.session_id?.trim() || null;
  const durationMs = computeAttemptDurationMs(execution, nowMs);
  const ended = Boolean(execution.ended_at);

  return (
    <div className="flex flex-col" data-testid="loop-execution-facts">
      {sessionId !== null ? (
        <AttemptSessionRow sessionGone={sessionGone} sessionId={sessionId} />
      ) : null}
      {execution.started_at ? (
        <PropertyRow label="Started" mono>
          <Time iso={execution.started_at} />
        </PropertyRow>
      ) : (
        <PropertyRow label="Waiting since" mono>
          <Time iso={execution.queued_at} />
        </PropertyRow>
      )}
      {execution.ended_at ? (
        <PropertyRow label="Ended" mono>
          <Time iso={execution.ended_at} />
        </PropertyRow>
      ) : null}
      {durationMs !== null ? (
        <PropertyRow label={ended ? "Took" : "Running for"} mono>
          {formatDuration(durationMs)}
        </PropertyRow>
      ) : null}
      {execution.started_at ? (
        <PropertyRow label={ended ? "Tokens" : "Tokens so far"} mono>
          {formatTokenCount(execution.tokens_used)}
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
  if (detailPending) {
    return (
      <SkeletonRegion className="flex min-h-0 flex-1 flex-col p-5" label="Loading attempt">
        <SkeletonRows count={5} />
      </SkeletonRegion>
    );
  }
  if (detailError) {
    return (
      <div className="p-5">
        <Alert data-testid="loop-execution-detail-error" variant="neutral">
          <AlertTitle>Couldn&apos;t load this attempt</AlertTitle>
          {onRetryDetail ? (
            <AlertDescription>
              <Button
                data-testid="loop-execution-detail-retry"
                onClick={onRetryDetail}
                size="sm"
                type="button"
                variant="outline"
              >
                Try again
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
          <AlertTitle>Couldn&apos;t confirm this attempt for this step</AlertTitle>
          <AlertDescription>
            This execution record is missing step, item, or round coordinates, so its result
            can&apos;t be viewed or saved here.
          </AlertDescription>
        </Alert>
      </div>
    );
  }
  return <Empty title="This attempt is no longer available" />;
}
