import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * Secondary body sections of the Always-On Companion Panel (S3):
 * - Active watches & schedules (per-job durable `last_read_status`, timezone, Preview read, Switch)
 * - Recent check-ins / Activity (honest `read_status` and expandable tool calls)
 * - Memory & Connected MCP tools
 */
import { CompanionActivity } from "./companion-activity";
import type { CompanionActivity as ActivityModel } from "../../../lib/companion-activity";
import { Brain, CalendarClock, Eye, Plus, TriangleAlert } from "@compozy/ui/icons";

import { Button, Eyebrow, Pill, Switch, useRelativeTick } from "@compozy/ui";

import {
  CheckInHistoryToolCalls,
  JobReadStatusPill,
  agentNextWakeLine,
  checkInReason,
  formatRelativeClock,
  unreadSources,
  unsatisfiedReadRows,
  type AgentInstanceCheckIn,
  type AgentInstancePayload,
} from "@/systems/agent/companion-view";
import { automationRunBadge, type AutomationJob } from "@/systems/automation/schedule-view";

import {
  formatJobCadence,
  formatJobNextRun,
  type CompanionMcpServerView,
} from "./always-on-companion-types";

function ScheduleStatus({ job }: { job: AutomationJob }) {
  const locale = useLocale();
  if (job.delivery_mode === "act") {
    const run = automationRunBadge(job, locale);
    return (
      <Pill size="xs" tone={run.tone}>
        {run.label}
      </Pill>
    );
  }
  return job.last_read_status?.read_status ? (
    <JobReadStatusPill status={job.last_read_status.read_status} />
  ) : (
    <Pill size="xs" tone="neutral">
      {m.session_background_not_checked_yet({}, { locale })}
    </Pill>
  );
}

export function CompanionSchedulesSection({
  instance,
  jobs,
  timeZone,
  now,
  readOnly,
  canOpenSettings,
  hasMoreJobs = false,
  loadingMoreJobs = false,
  onLoadMoreJobs,
  onAddWatch,
  onPreviewJob,
  onToggleJob,
}: {
  instance: Pick<AgentInstancePayload, "checks_enabled" | "next_wake">;
  jobs: readonly AutomationJob[];
  /** The automation zone of the computer, which a schedule without a zone inherits. */
  timeZone?: string;
  now?: Date;
  readOnly: boolean;
  canOpenSettings: boolean;
  hasMoreJobs?: boolean;
  loadingMoreJobs?: boolean;
  onLoadMoreJobs?: () => void;
  onAddWatch?: () => void;
  onPreviewJob?: (job: AutomationJob) => void;
  onToggleJob?: (job: AutomationJob, enabled: boolean) => void;
}) {
  const locale = useLocale();
  const tick = useRelativeTick(instance.next_wake?.at ?? "");
  const checksEnabled = instance.checks_enabled;
  const ambientNextWake = agentNextWakeLine(instance, now?.getTime() ?? tick, locale);

  return (
    <section
      aria-label={m.session_background_schedules_and_watches({}, { locale })}
      className="flex flex-col gap-3 p-4"
    >
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">
          {m.session_background_schedules_watches({}, { locale })}
        </Eyebrow>
        {canOpenSettings && !readOnly && onAddWatch ? (
          <Button onClick={onAddWatch} size="xs" type="button" variant="quiet">
            <Plus aria-hidden="true" className="size-3" />
            {m.session_background_add_watch({}, { locale })}
          </Button>
        ) : null}
      </div>

      <div className="flex items-center justify-between gap-2 rounded-md bg-sunken px-3 py-2 text-small-body">
        <span className="flex min-w-0 items-center gap-1.5 text-muted-foreground">
          <CalendarClock aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span className="truncate">
            {checksEnabled
              ? ambientNextWake || m.session_background_ambient_check_ins_enabled({}, { locale })
              : m.session_background_ambient_check_ins_off({}, { locale })}
          </span>
        </span>
        <Pill size="xs" tone={checksEnabled ? "success" : "neutral"}>
          {checksEnabled
            ? m.session_background_on({}, { locale })
            : m.session_background_off({}, { locale })}
        </Pill>
      </div>

      {jobs.length === 0 ? (
        <p className="text-small-body text-muted-foreground">
          {m.session_background_no_scheduled_watches_yet_add_one_in_settings({}, { locale })}
        </p>
      ) : (
        <ul className="flex flex-col divide-y divide-line-soft">
          {jobs.map(job => {
            const nextRun = formatJobNextRun(job, timeZone, locale);
            const readStatus = job.delivery_mode === "act" ? undefined : job.last_read_status;
            const unsatisfied = readStatus?.unsatisfied_reads ?? [];
            return (
              <li
                className="flex flex-col gap-2 py-2.5 first:pt-0 last:pb-0"
                data-testid={`companion-job-${job.id}`}
                key={job.id}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="flex min-w-0 flex-col gap-0.5">
                    <span className="truncate text-small-body font-medium text-fg">{job.name}</span>
                    <span className="text-eyebrow text-subtle">
                      {formatJobCadence(job, timeZone, locale)}
                    </span>
                    {nextRun ? (
                      <span className="text-eyebrow text-subtle tabular-nums">
                        {m.session_background_next_schedule_prefix({}, { locale })} {nextRun}
                      </span>
                    ) : null}
                  </div>
                  {onToggleJob ? (
                    <Switch
                      aria-label={m.session_background_enable_name({ name: job.name }, { locale })}
                      checked={job.enabled}
                      disabled={readOnly}
                      onCheckedChange={checked => onToggleJob(job, checked)}
                      size="sm"
                    />
                  ) : null}
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <ScheduleStatus job={job} />
                    {readStatus?.error_code ? (
                      <span className="font-mono text-mono-id text-destructive">
                        {readStatus.error_code}
                      </span>
                    ) : null}
                  </div>
                  {!readOnly && onPreviewJob ? (
                    <Button
                      aria-label={m.session_background_preview_read_name(
                        { name: job.name },
                        { locale }
                      )}
                      onClick={() => onPreviewJob(job)}
                      size="xs"
                      type="button"
                      variant="quiet"
                    >
                      <Eye aria-hidden="true" className="size-3" />
                      {m.session_background_preview_read({}, { locale })}
                    </Button>
                  ) : null}
                </div>
                {unsatisfied.length > 0 ? (
                  <p className="flex items-center gap-1.5 text-eyebrow text-warning">
                    <TriangleAlert aria-hidden="true" className="size-3 shrink-0" />
                    <span>
                      {m.session_background_missing_reads({}, { locale })}{" "}
                      {unsatisfiedReadRows(unsatisfied, locale)
                        .map(row => [row.server, row.name].filter(Boolean).join(" · "))
                        .join(", ")}
                    </span>
                  </p>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
      {hasMoreJobs && onLoadMoreJobs ? (
        <div className="flex justify-center pt-1">
          <Button
            data-testid="companion-schedules-load-more"
            disabled={loadingMoreJobs}
            onClick={onLoadMoreJobs}
            size="xs"
            type="button"
            variant="secondary"
          >
            {loadingMoreJobs
              ? m.session_background_loading_more({}, { locale })
              : m.session_background_load_more_schedules({}, { locale })}
          </Button>
        </div>
      ) : null}
    </section>
  );
}

export function CompanionActivitySection({
  checkIns,
  activity,
  readOnly = false,
}: {
  checkIns: readonly AgentInstanceCheckIn[];
  activity?: ActivityModel;
  readOnly?: boolean;
}) {
  const checks = <RecentCompanionChecks checkIns={checkIns} />;
  if (!activity) return checks;
  return (
    <CompanionActivity activity={activity} readOnly={readOnly}>
      {checks}
    </CompanionActivity>
  );
}

/** A check that missed a source says so first, and never as "nothing new". */
function CheckHeadline({ item }: { item: AgentInstanceCheckIn }) {
  const locale = useLocale();
  const source = unreadSources(item.unsatisfied_reads, locale);
  return (
    <span className="flex min-w-0 items-start gap-1.5 text-small-body font-medium text-fg wrap-anywhere">
      {item.read_status === "incomplete_read" ? (
        <span className="flex h-lh shrink-0 items-center">
          <TriangleAlert aria-hidden="true" className="size-3.5 text-warning" />
        </span>
      ) : null}
      {source
        ? m.session_background_follow_failed({ source }, { locale })
        : item.detail || checkInReason(item.reason, locale)}
    </span>
  );
}

function RecentCompanionChecks({ checkIns }: { checkIns: readonly AgentInstanceCheckIn[] }) {
  const locale = useLocale();

  const recent = checkIns.slice(0, 5);
  const now = useRelativeTick(recent.map(item => item.created_at).join());
  return (
    <section
      aria-label={m.session_background_recent_check_ins({}, { locale })}
      className="flex flex-col gap-2.5 px-4 pb-4"
    >
      <Eyebrow className="text-fg">{m.session_background_recent_check_ins({}, { locale })}</Eyebrow>
      {recent.length === 0 ? (
        <p className="text-small-body text-muted-foreground">
          {m.session_background_no_check_ins_recorded_yet({}, { locale })}
        </p>
      ) : (
        <ul className="flex flex-col divide-y divide-line-soft">
          {recent.map(item => (
            <li className="flex flex-col gap-1.5 py-2.5 first:pt-0 last:pb-0" key={item.id}>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <CheckHeadline item={item} />
                <div className="flex items-center gap-1.5">
                  {item.read_status ? <JobReadStatusPill status={item.read_status} /> : null}
                  <span className="text-eyebrow text-subtle tabular-nums">
                    {formatRelativeClock(item.created_at, now, locale)}
                  </span>
                </div>
              </div>
              {item.tool_calls.length > 0 ||
              item.read_status === "incomplete_read" ||
              item.unsatisfied_reads.length > 0 ? (
                <CheckInHistoryToolCalls
                  calls={item.tool_calls}
                  evidence={item.read_evidence}
                  readStatus={item.read_status}
                  unsatisfiedReads={item.unsatisfied_reads}
                  keptProposals={item.result === "reported"}
                />
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

export function CompanionMemoryToolsSection({
  memoryRulesCount,
  memoryNotesCount,
  mcpServers,
}: {
  memoryRulesCount: number;
  memoryNotesCount: number;
  mcpServers: readonly CompanionMcpServerView[];
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-2.5 border-t border-line-soft pt-3.5">
      <div className="flex items-center justify-between text-small-body">
        <span className="flex items-center gap-2 text-muted-foreground">
          <Brain aria-hidden="true" className="size-3.5 text-subtle" />
          {m.session_background_protected_memory_rules({}, { locale })}
        </span>
        <span className="font-medium text-fg tabular-nums">
          {memoryRulesCount}
          {memoryNotesCount > 0 ? (
            <span className="font-normal text-subtle">
              {" "}
              · {memoryNotesCount} {m.session_background_notes_suffix({}, { locale })}
            </span>
          ) : null}
        </span>
      </div>
      {mcpServers.length > 0 ? (
        <div className="flex flex-wrap gap-1.5 pt-0.5" data-testid="companion-mcp-servers">
          {mcpServers.map(server => (
            <Pill key={server.name} size="sm" tone="neutral">
              <span>{server.name}</span>
              <span className="text-subtle">
                ·{" "}
                {server.canWrite
                  ? m.session_background_read_change({}, { locale })
                  : m.session_background_read_only({}, { locale })}
              </span>
            </Pill>
          ))}
        </div>
      ) : (
        <p className="text-eyebrow text-subtle">
          {m.session_background_no_mcp_servers_connected_in_this_scope({}, { locale })}
        </p>
      )}
    </div>
  );
}
