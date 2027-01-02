import {
  deliveryCheckAlert,
  isSilentDeliveryCheck,
  type SessionReportData,
} from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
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
import { unreadSources } from "@/systems/agent/companion-view";

import { useReportSource } from "../../../hooks/use-report-source";
import { goalReport } from "../../../lib/goal-report";
import { reportClock } from "../../../lib/session-away";
import { SessionReportSendContext } from "../../../lib/session-report-send";
import { useSessionReportPart } from "../../../hooks/use-session-report-part";
import { isLostWake, isScheduledBriefingReport, reportPayload } from "../../../lib/session-report";
import { CheckTicks } from "../always-on-hover-card";
import { AwayDigest } from "./away-digest";
import { DayReport } from "./day-report";
import { DeliveryReport } from "./delivery-report";
import { GoalReport } from "./goal-report";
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
  source: string,
  streak: number,
  locale: Locale
): string {
  const headline =
    (source ? m.session_background_follow_failed({ source }, { locale }) : detail) ||
    (incomplete
      ? m.session_background_required_external_reads_were_incomplete_so_no_absence({}, { locale })
      : m.session_background_the_check_stopped_before_it_was_done({}, { locale }));
  return streak > 1
    ? m.session_background_headline_thats_streak_in_a_row({ headline, streak }, { locale })
    : headline;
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
  const locale = useLocale();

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
            {m.session_background_after_2({}, { locale })} {instance?.fatigue_limit}{" "}
            {m.session_background_failures_in_a_row_heartbeats_pause_on_their({}, { locale })}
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
  const locale = useLocale();

  const navigate = useNavigate();
  const computerId = useCurrentComputerId();
  const payload = reportPayload(data, locale);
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
  const body = formatFailureBody(
    detail,
    incomplete,
    unreadSources(unsatisfiedReads, locale),
    instance?.failure_streak ?? 0,
    locale
  );
  const showHeartbeatLink = Boolean(instance && !isRemoteComputerId(computerId));
  return (
    <Notice
      actions={
        <>
          <AskButton prompt={m.session_background_try_check_again_prompt({}, { locale })}>
            {m.session_background_try_again_2({}, { locale })}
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
              {m.session_background_see_heartbeat({}, { locale })}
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
      title={
        incomplete
          ? m.session_background_couldnt_verify_this_check({}, { locale })
          : m.session_background_i_couldnt_finish_this_check({}, { locale })
      }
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
  const locale = useLocale();

  const { reason, detail } = reportPayload(data, locale);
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
  const locale = useLocale();

  const payload = reportPayload(data, locale);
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
          prompt={
            subject
              ? m.session_background_try_subject_again_prompt({ subject }, { locale })
              : m.session_background_try_that_again_prompt({}, { locale })
          }
        >
          {m.session_background_ask_it_to_try_again({}, { locale })}
        </AskButton>
      }
      agent={agent}
      outcome={
        provider
          ? m.session_background_didnt_happen({}, { locale })
          : m.session_background_didnt_run({}, { locale })
      }
      session={session}
      subject={subject}
      title={
        provider
          ? m.session_background_label_s_request_ended_early({ label: agent.label }, { locale })
          : m.session_background_label_s_request_went_unanswered({ label: agent.label }, { locale })
      }
      when={reportClock(data.created_at)}
      why={
        provider
          ? m.session_background_the_agent_stopped_waiting_for_an_answer_before({}, { locale })
          : m.session_background_nobody_answered_in_time_so_it_wasnt_allowed({}, { locale })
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
  const locale = useLocale();

  const source = useReportSource(reportPayload(data, locale).sessionId, instances);
  return (
    <Notice
      actions={
        <AskButton prompt={m.session_background_pick_it_back_up_prompt({}, { locale })}>
          {m.session_background_pick_it_back_up({}, { locale })}
        </AskButton>
      }
      agent={agent}
      body={m.session_background_compozy_os_restarted_while_label_was_waiting_for(
        { label: source.agent.label },
        { locale }
      )}
      title={m.session_background_label_s_work_stopped({ label: source.agent.label }, { locale })}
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
  const locale = useLocale();

  const alert = deliveryCheckAlert(data.payload);
  if (alert) return <DeliveryReport agent={agent} alert={alert} data={data} />;
  const goal = goalReport(data.payload);
  if (goal) return <GoalReport agent={agent} data={data} goal={goal} />;
  switch (data.kind) {
    case "proposal": {
      const { skillReviewId } = reportPayload(data, locale);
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
      return isScheduledBriefingReport(data, reportPayload(data, locale)) ? (
        <ScheduledBriefingCard agent={agent} data={data} instance={instance} />
      ) : (
        <ActivityReport agent={agent} data={data} instance={instance} />
      );
    case "failure":
      return <FailureBody agent={agent} data={data} instance={instance} />;
    case "approval_expired":
      return <ExpiredApproval data={data} instances={instances} />;
    case "interrupted": {
      const { cause, detail } = reportPayload(data, locale);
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
          body={m.session_background_i_tried_to_start_a_fresh_conversation_and({}, { locale })}
          title={m.session_background_still_in_this_conversation({}, { locale })}
          when={reportClock(data.created_at)}
        />
      );
    case "rotated":
      return (
        <>
          <ContextRotatedNotice agent={agent} when={reportClock(data.created_at)} />
          <RotatedMarker predecessorId={reportPayload(data, locale).sessionId} />
        </>
      );
    case "rotation_deferred":
      return (
        <ContextBlockedReport
          agent={agent}
          blockers={reportPayload(data, locale).blockers}
          when={reportClock(data.created_at)}
        />
      );
    default:
      return null;
  }
}

export function SessionReportPart({ data: published }: { data: SessionReportData }) {
  const locale = useLocale();
  const { data, instance, instances, agent, digest, resumable, leads, unsure } =
    useSessionReportPart(published);
  const showDigest = Boolean(leads && digest);
  const showBody = !digest?.foldedIds.has(data.report_id);
  const showUnsure = Boolean(unsure && data.kind !== "proposal");
  if (isSilentDeliveryCheck(data.payload) || (!showDigest && !showBody && !showUnsure)) {
    return null;
  }
  return (
    <div
      className="flex min-w-0 flex-col gap-5 wrap-anywhere"
      data-testid={`session-report-${data.kind}`}
    >
      {showDigest && digest ? (
        <AwayDigest
          action={digest.paused && resumable ? <ResumeAction instances={[resumable]} /> : undefined}
          agent={agent}
          digest={digest}
        />
      ) : null}
      {showBody ? (
        <DayReport agent={agent} data={data} instance={instance}>
          <ReportBody
            agent={agent}
            data={data}
            instance={instance}
            instances={instances}
            unsure={unsure}
          />
        </DayReport>
      ) : null}
      {showUnsure ? (
        <p className="text-eyebrow text-subtle">
          {m.session_background_this_may_not_have_reached_label({ label: agent.label }, { locale })}
        </p>
      ) : null}
    </div>
  );
}
