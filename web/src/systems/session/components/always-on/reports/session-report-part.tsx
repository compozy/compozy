import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
/**
 * One `session.report` in the transcript. It starts no turn; a pick goes through the daemon, and
 * the other actions send ordinary prompts.
 */
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { use, type ReactNode } from "react";

import { Button } from "@compozy/ui";

import {
  ReportToolCalls,
  agentInstanceBinding,
  agentInstanceCheckInsOptions,
  type AgentInstanceCheckIn,
  type AgentInstancePayload,
} from "@/systems/agent";

import { useReportSource } from "../../../hooks/use-report-source";
import { reportClock } from "../../../lib/session-away";
import { SessionReportSendContext } from "../../../lib/session-report-send";
import { useSessionReportPart } from "../../../hooks/use-session-report-part";
import { isLostWake, isScheduledBriefingReport, reportPayload } from "../../../lib/session-report";
import type { SessionReportData } from "../../../types";
import { CheckTicks } from "../always-on-hover-card";
import { AwayDigest } from "./away-digest";
import type { ReportAgent } from "../../../lib/session-report-identity";
import {
  ContextBlockedReport,
  ContextFullReport,
  ContextRotatedNotice,
  WakeLostReport,
} from "./pause-reports";
import { ResumeAction, UnattendedPauseReport } from "./unattended-pause-report";
import { ActivityReport, ProposalReport } from "./proposal-report";
import { Notice, SettledAsk } from "./report-entry";
import { RotatedMarker } from "./rotated-marker";
import { ScheduledBriefingCard } from "./scheduled-briefing-card";
import { SkillReviewCard } from "./skill-review-card";

const NO_INSTANCE = { id: "", profile_name: "" };

const MAYBE_NOT_RECEIVED = (label: string) => `This may not have reached ${label}.`;

function AskButton({ prompt, children }: { prompt: string; children: ReactNode }) {
  const send = use(SessionReportSendContext);
  if (!send) return null;
  return (
    <Button onClick={() => send(prompt)} size="sm" type="button" variant="secondary">
      {children}
    </Button>
  );
}

function formatFailureBody(
  detail: string | undefined,
  incomplete: boolean,
  streak: number
): string {
  const headline =
    detail ||
    (incomplete
      ? "Required external reads were incomplete, so no absence claim was made."
      : "The check stopped before it was done.");
  return streak > 1 ? `${headline} That's ${streak} in a row.` : headline;
}

function FailureReportDetail({
  hasAudit,
  incomplete,
  instance,
  payload,
  ticks,
}: {
  hasAudit: boolean;
  incomplete: boolean;
  instance: AgentInstancePayload | undefined;
  payload: ReturnType<typeof reportPayload>;
  ticks: readonly AgentInstanceCheckIn[];
}) {
  return (
    <div className="flex flex-col gap-3">
      {hasAudit ? (
        <ReportToolCalls
          defaultOpen={incomplete}
          instance={instance}
          occurrence={payload.occurrenceId}
          readEvidence={payload.readEvidence}
          readStatus={payload.readStatus}
          summary={payload.toolCalls}
          unsatisfiedReads={payload.unsatisfiedReads}
        />
      ) : null}
      {ticks.length > 0 ? (
        <div className="flex max-w-xs flex-col gap-1.5">
          <CheckTicks checkIns={ticks} />
          <span className="text-eyebrow text-subtle">
            After {instance?.fatigue_limit} failures in a row, heartbeats pause on their own.
          </span>
        </div>
      ) : null}
    </div>
  );
}

function FailureReport({
  agent,
  data,
  instance,
}: {
  agent: ReportAgent;
  data: SessionReportData;
  instance: AgentInstancePayload | undefined;
}) {
  const navigate = useNavigate();
  const computerId = useCurrentComputerId();
  const payload = reportPayload(data);
  const { detail, reason, readStatus, readEvidence, unsatisfiedReads, toolCalls } = payload;
  const incomplete =
    reason === "incomplete_read" || readStatus === "incomplete_read" || unsatisfiedReads.length > 0;
  const hasAudit =
    incomplete || readEvidence.length > 0 || Boolean(toolCalls && toolCalls.total > 0);
  const { data: checkIns } = useQuery({
    ...agentInstanceCheckInsOptions(instance ?? NO_INSTANCE, computerId),
    enabled: Boolean(instance),
  });
  const ticks = [...(checkIns?.check_ins ?? [])].reverse();
  const body = formatFailureBody(detail, incomplete, instance?.failure_streak ?? 0);
  const showHeartbeatLink = Boolean(instance && !isRemoteComputerId(computerId));
  return (
    <Notice
      actions={
        <>
          <AskButton prompt="Try that check again and tell me what stopped it.">
            Try again
          </AskButton>
          {showHeartbeatLink && instance ? (
            <Button
              onClick={() =>
                void navigate({
                  to: "/agents/$name/$page",
                  params: { name: instance.agent_name, page: "check-ins" },
                  search: agentInstanceBinding(instance),
                })
              }
              size="sm"
              type="button"
              variant="ghost"
            >
              See heartbeat
            </Button>
          ) : null}
        </>
      }
      agent={agent}
      body={body}
      detail={
        hasAudit || ticks.length > 0 ? (
          <FailureReportDetail
            hasAudit={hasAudit}
            incomplete={incomplete}
            instance={instance}
            payload={payload}
            ticks={ticks}
          />
        ) : null
      }
      state="failed"
      title={incomplete ? "Couldn't verify this check" : "I couldn't finish this check"}
      when={reportClock(data.created_at)}
    />
  );
}

/** A failure report's reason picks its telling: the brake, a lost wake, a full context, or a check. */
function FailureBody({
  agent,
  data,
  instance,
}: {
  agent: ReportAgent;
  data: SessionReportData;
  instance: AgentInstancePayload | undefined;
}) {
  const { reason, detail } = reportPayload(data);
  const when = reportClock(data.created_at);
  if (isLostWake(data.kind, undefined, reason)) {
    return (
      <WakeLostReport agent={agent} detail={detail === reason ? undefined : detail} when={when} />
    );
  }
  switch (reason) {
    case "unattended":
      return (
        <UnattendedPauseReport
          agent={agent}
          instance={instance}
          instanceId={data.instance_id}
          reportId={data.report_id}
          when={when}
        />
      );
    case "context_exhausted":
      return <ContextFullReport agent={agent} when={when} />;
    default:
      return <FailureReport agent={agent} data={data} instance={instance} />;
  }
}

function ExpiredApproval({
  data,
  instances,
}: {
  data: SessionReportData;
  instances: readonly AgentInstancePayload[];
}) {
  const payload = reportPayload(data);
  const { agent, session } = useReportSource(payload.sessionId, instances);
  const provider = payload.expiredBy === "provider";
  const tool = payload.tool === "provider" ? undefined : payload.tool;
  // The resource is what it wanted to run or change; without one, the tool and its action
  // name the request. Older reports carry only the tool.
  const subject =
    payload.resource ?? ([tool, payload.action].filter(Boolean).join(" ") || undefined);
  return (
    <SettledAsk
      actions={
        <AskButton
          prompt={subject ? `Try ${subject} again, I'm here now.` : "Try that again, I'm here now."}
        >
          Ask it to try again
        </AskButton>
      }
      agent={agent}
      outcome={provider ? "Didn't happen" : "Didn't run"}
      session={session}
      subject={subject}
      title={
        provider
          ? `${agent.label}'s request ended early`
          : `${agent.label}'s request went unanswered`
      }
      when={reportClock(data.created_at)}
      why={
        provider
          ? "The agent stopped waiting for an answer before you got to it."
          : "Nobody answered in time, so it wasn't allowed."
      }
    />
  );
}

function InterruptedReport({
  agent,
  data,
  instances,
}: {
  agent: ReportAgent;
  data: SessionReportData;
  instances: readonly AgentInstancePayload[];
}) {
  const source = useReportSource(reportPayload(data).sessionId, instances);
  return (
    <Notice
      actions={
        <AskButton prompt="Pick the work back up where it stopped.">Pick it back up</AskButton>
      }
      agent={agent}
      body={`CompozyOS restarted while ${source.agent.label} was waiting for your answer, so its work stopped there.`}
      title={`${source.agent.label}'s work stopped`}
      when={reportClock(data.created_at)}
    />
  );
}

function ReportBody({
  agent,
  data,
  instance,
  instances,
  unsure,
}: {
  agent: ReportAgent;
  data: SessionReportData;
  instance: AgentInstancePayload | undefined;
  instances: readonly AgentInstancePayload[];
  unsure: boolean;
}) {
  switch (data.kind) {
    case "proposal": {
      const { skillReviewId } = reportPayload(data);
      return skillReviewId ? (
        <SkillReviewCard
          agent={agent}
          instanceId={data.instance_id}
          reviewId={skillReviewId}
          when={reportClock(data.created_at)}
        />
      ) : (
        <ProposalReport agent={agent} data={data} instance={instance} unsure={unsure} />
      );
    }
    case "scheduled_briefing":
      return <ScheduledBriefingCard agent={agent} data={data} instance={instance} />;
    case "activity":
      return isScheduledBriefingReport(data, reportPayload(data)) ? (
        <ScheduledBriefingCard agent={agent} data={data} instance={instance} />
      ) : (
        <ActivityReport agent={agent} data={data} instance={instance} />
      );
    case "failure":
      return <FailureBody agent={agent} data={data} instance={instance} />;
    case "approval_expired":
      return <ExpiredApproval data={data} instances={instances} />;
    case "interrupted": {
      const { cause, detail } = reportPayload(data);
      return isLostWake(data.kind, cause) ? (
        <WakeLostReport
          agent={agent}
          detail={detail === cause ? undefined : detail}
          when={reportClock(data.created_at)}
        />
      ) : (
        <InterruptedReport agent={agent} data={data} instances={instances} />
      );
    }
    case "rotation_failed":
      return (
        <Notice
          agent={agent}
          body="I tried to start a fresh conversation and couldn't, so we stay here. You don't need to do anything."
          title="Still in this conversation"
          when={reportClock(data.created_at)}
        />
      );
    case "rotated":
      return (
        <>
          <ContextRotatedNotice agent={agent} when={reportClock(data.created_at)} />
          <RotatedMarker predecessorId={reportPayload(data).sessionId} />
        </>
      );
    case "rotation_deferred":
      return (
        <ContextBlockedReport
          agent={agent}
          blockers={reportPayload(data).blockers}
          when={reportClock(data.created_at)}
        />
      );
    default:
      return null;
  }
}

export function SessionReportPart({ data: published }: { data: SessionReportData }) {
  const { data, instance, instances, agent, digest, resumable, leads, unsure } =
    useSessionReportPart(published);
  return (
    <div
      className="flex min-w-0 flex-col gap-5 py-2 wrap-anywhere"
      data-testid={`session-report-${data.kind}`}
    >
      {leads && digest ? (
        <AwayDigest
          action={digest.paused && resumable ? <ResumeAction instances={[resumable]} /> : undefined}
          agent={agent}
          digest={digest}
        />
      ) : null}
      {digest?.foldedIds.has(data.report_id) ? null : (
        <ReportBody
          agent={agent}
          data={data}
          instance={instance}
          instances={instances}
          unsure={unsure}
        />
      )}
      {unsure && data.kind !== "proposal" ? (
        <p className="text-eyebrow text-subtle">{MAYBE_NOT_RECEIVED(agent.label)}</p>
      ) : null}
    </div>
  );
}
