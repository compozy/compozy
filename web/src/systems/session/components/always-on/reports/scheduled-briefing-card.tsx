import type { SessionReportData } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * Informational scheduled briefing card (`report_always` / `scheduled_briefing`).
 * Renders `summary.title` + `summary.body`, verified read status, read evidence, and audited tool
 * calls — strictly informational with zero Pick/Snooze/Dismiss buttons.
 */
import { CalendarClock } from "@compozy/ui/icons";

import { AgentAvatar, Pill } from "@compozy/ui";

import { JobReadStatusPill, ReportToolCalls, type AgentInstancePayload } from "@/systems/agent";
import { PROFILE_SPRITE_URL } from "@/systems/profiles/lib/profile-identity";

import { reportClock } from "../../../lib/session-away";
import { reportPayload } from "../../../lib/session-report";
import type { ReportAgent } from "../../../lib/session-report-identity";

function briefingParagraphs(body: string): string[] {
  return body
    .split(/\r?\n/)
    .map(line => line.trim())
    .filter(Boolean);
}

export function ScheduledBriefingCard({
  agent,
  data,
  instance,
}: {
  agent: ReportAgent;
  data: SessionReportData;
  instance: AgentInstancePayload | undefined;
}) {
  const locale = useLocale();

  const payload = reportPayload(data, locale);
  const title = payload.summary?.title || m.session_background_scheduled_briefing({}, { locale });
  const body = payload.summary?.body || payload.detail || "";
  const lines = briefingParagraphs(body);
  const hasIncomplete =
    payload.readStatus === "incomplete_read" || payload.unsatisfiedReads.length > 0;
  const when = reportClock(data.created_at);

  return (
    <article
      aria-label={title}
      className="flex gap-4 rounded-lg bg-card p-4 shadow-card"
      data-testid="scheduled-briefing-card"
    >
      <AgentAvatar
        appearance={agent.appearance}
        className="mt-0.5"
        label={agent.label}
        provider={agent.provider}
        quietIdle
        size={36}
        spriteUrl={PROFILE_SPRITE_URL}
        state={hasIncomplete ? "failed" : "idle"}
      />
      <div className="flex min-w-0 flex-1 flex-col gap-3">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="text-eyebrow text-subtle">{agent.label}</span>
            <h3 className="text-item-title font-medium text-fg-strong">{title}</h3>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Pill size="sm" tone="info">
              <CalendarClock aria-hidden="true" className="size-3" />
              {m.session_background_scheduled_briefing({}, { locale })}
            </Pill>
            {payload.readStatus ? <JobReadStatusPill status={payload.readStatus} /> : null}
            {when ? <span className="text-eyebrow text-subtle tabular-nums">{when}</span> : null}
          </div>
        </div>
        {lines.length > 1 ? (
          <ul className="flex list-disc flex-col gap-1 ps-5 text-body text-fg-2">
            {lines.map(line => (
              <li key={line}>{line.replace(/^[-*•]\s+/, "")}</li>
            ))}
          </ul>
        ) : body ? (
          <p className="text-body text-fg-2">{body}</p>
        ) : null}
        <ReportToolCalls
          defaultOpen={hasIncomplete}
          instance={instance}
          occurrence={payload.occurrenceId}
          readEvidence={payload.readEvidence}
          readStatus={payload.readStatus}
          summary={payload.toolCalls}
          unsatisfiedReads={payload.unsatisfiedReads}
        />
      </div>
    </article>
  );
}
