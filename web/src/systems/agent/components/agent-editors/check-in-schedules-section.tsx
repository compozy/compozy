import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/**
 * Scheduled Responsibilities section (`S5`) inside the Check-ins & Schedules editor:
 * lists, creates, edits, toggles, previews, and deletes `target_kind: "agent_instance"` jobs.
 */
import { Clock3, Eye, MoreHorizontal, Plus } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  ConfirmDialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Empty,
  FieldHeader,
  HelpTip,
  Pill,
  SkeletonRegion,
  SkeletonRows,
  SkeletonText,
  Switch,
  Time,
  toast,
} from "@compozy/ui";

import { automationReadStatusBadge } from "@/systems/automation";
import { automationRunBadge, type AutomationJob } from "@/systems/automation/schedule-view";

import type { AgentToolChoice } from "../../adapters/agent-heartbeat-api";
import type { AgentInstanceSchedulesModel } from "../../hooks/use-agent-instance-schedules";
import {
  createBlankScheduleDraft,
  formatJobCadence,
  scheduleDraftFromJob,
  type AgentScheduleDraft,
} from "../../lib/agent-schedule-draft";
import { CheckInScheduleModal } from "./check-in-schedule-modal";
import { EditorCard } from "./rich-controls";

export interface CheckInSchedulesSectionProps {
  schedules: AgentInstanceSchedulesModel;
  /** The zone of the check-in file, which a new schedule starts from. */
  defaultTimezone: string;
  readTools: readonly AgentToolChoice[];
  readOnly: boolean;
  onPreviewJob: (job: AutomationJob) => void;
}

export function CheckInSchedulesSection({
  schedules,
  defaultTimezone,
  readTools,
  readOnly,
  onPreviewJob,
}: CheckInSchedulesSectionProps) {
  const locale = useLocale();

  const [modalState, setModalState] = useState<
    | { open: false }
    | { open: true; mode: "create"; draft: AgentScheduleDraft }
    | { open: true; mode: "edit"; job: AutomationJob; draft: AgentScheduleDraft }
  >({ open: false });
  const [deletingJob, setDeletingJob] = useState<AutomationJob | null>(null);

  const openModal = (job?: AutomationJob) => {
    setModalState(
      job
        ? {
            open: true,
            mode: "edit",
            job,
            draft: scheduleDraftFromJob(job, schedules.timeZone ?? defaultTimezone),
          }
        : { open: true, mode: "create", draft: createBlankScheduleDraft(defaultTimezone) }
    );
  };

  const handleToggle = async (job: AutomationJob, checked: boolean) => {
    try {
      await schedules.toggleEnabled(job, checked);
    } catch (error) {
      toast.error(
        error instanceof Error
          ? error.message
          : m.agent_editors_couldnt_update_schedule({}, { locale })
      );
    }
  };

  return (
    <EditorCard className="gap-4">
      <div
        className="flex min-h-button-sm flex-wrap items-center justify-between gap-2"
        data-testid="active-schedules-card"
      >
        <FieldHeader>
          <h3 className="text-item-title font-medium text-fg-strong">
            {m.agent_editors_schedules_watches({}, { locale })}
          </h3>
          <HelpTip label={m.agent_editors_about_schedules_and_watches({}, { locale })}>
            {m.agent_editors_timed_checks_and_briefings_that_verify_connected_apps({}, { locale })}
          </HelpTip>
        </FieldHeader>
        {/* An empty list offers the same action in its own body. */}
        {schedules.isError || schedules.jobs.length > 0 ? (
          <Button
            disabled={readOnly}
            onClick={() => openModal()}
            size="sm"
            type="button"
            variant="secondary"
          >
            <Plus aria-hidden="true" className="size-3.5" />
            {m.agent_editors_add_schedule({}, { locale })}
          </Button>
        ) : null}
      </div>

      <ScheduleList
        schedules={schedules}
        readOnly={readOnly}
        openModal={openModal}
        onPreviewJob={onPreviewJob}
        handleToggle={handleToggle}
        setDeletingJob={setDeletingJob}
      />
      <ScheduleEvents schedules={schedules} />
      {modalState.open ? (
        <CheckInScheduleModal
          initialDraft={modalState.draft}
          mode={modalState.mode}
          onOpenChange={open => {
            if (!open) setModalState({ open: false });
          }}
          onSubmit={async draft => {
            if (modalState.mode === "edit") {
              await schedules.update(modalState.job, draft);
            } else {
              await schedules.create(draft);
            }
          }}
          open={modalState.open}
          readOnly={readOnly}
          readTools={readTools}
          saving={schedules.saving}
        />
      ) : null}

      <DeleteScheduleDialog
        schedules={schedules}
        deletingJob={deletingJob}
        onClose={() => setDeletingJob(null)}
      />
    </EditorCard>
  );
}

type ScheduleListProps = Pick<
  CheckInSchedulesSectionProps,
  "schedules" | "readOnly" | "onPreviewJob"
> & {
  openModal: (job?: AutomationJob) => void;
  handleToggle: (job: AutomationJob, checked: boolean) => Promise<void>;
  setDeletingJob: (job: AutomationJob) => void;
};

function ScheduleList(props: ScheduleListProps) {
  const { schedules, readOnly, openModal } = props;
  const locale = useLocale();
  return schedules.isError ? (
    <div className="flex items-center justify-between gap-2 rounded-md bg-sunken px-3.5 py-2.5 text-small-body text-muted-foreground">
      <span>{m.agent_editors_couldnt_load_schedules_for_this_agent({}, { locale })}</span>
      <Button onClick={schedules.refetch} size="xs" type="button" variant="secondary">
        {m.agent_editors_retry({}, { locale })}
      </Button>
    </div>
  ) : schedules.isLoading ? (
    <SkeletonRegion label={m.agent_editors_loading_schedules({}, { locale })}>
      <SkeletonRows
        className="divide-y divide-line-soft"
        count={2}
        rowClassName="gap-0.5 py-3 first:pt-0 last:pb-0"
      >
        <SkeletonText className="w-40 text-body" />
        <SkeletonText className="w-64 text-eyebrow" />
      </SkeletonRows>
    </SkeletonRegion>
  ) : schedules.jobs.length === 0 ? (
    <Empty
      action={
        <Button
          disabled={readOnly}
          onClick={() => openModal()}
          size="sm"
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" className="size-3.5" />
          {m.agent_editors_add_schedule({}, { locale })}
        </Button>
      }
      description={m.agent_editors_add_a_deadline_check_interval_watch_or_morning({}, { locale })}
      fill={false}
      icon={Clock3}
      size="compact"
      title={m.agent_editors_no_schedules_yet({}, { locale })}
    />
  ) : (
    <ul
      aria-label={m.agent_editors_scheduled_responsibilities({}, { locale })}
      className="flex flex-col divide-y divide-line-soft"
    >
      {schedules.jobs.map(job => (
        <ScheduleRow key={job.id} job={job} {...props} />
      ))}
    </ul>
  );
}

function ScheduleRow({
  job,
  schedules,
  readOnly,
  onPreviewJob,
  handleToggle,
  openModal,
  setDeletingJob,
}: ScheduleListProps & { job: AutomationJob }) {
  const locale = useLocale();
  const isDynamic = job.source === "dynamic";
  return (
    <li
      className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0"
      data-testid={`check-in-schedule-row-${job.id}`}
    >
      <ScheduleDetails job={job} schedules={schedules} />
      <div className="flex shrink-0 items-center gap-1.5">
        <Button onClick={() => onPreviewJob(job)} size="xs" type="button" variant="secondary">
          <Eye aria-hidden="true" className="size-3" />
          {m.agent_editors_preview_read({}, { locale })}
        </Button>
        <Switch
          aria-label={m.agent_editors_enable_name({ name: job.name }, { locale })}
          checked={job.enabled}
          disabled={readOnly || schedules.togglingId === job.id}
          onCheckedChange={checked => void handleToggle(job, checked)}
          size="sm"
        />
        {!readOnly && isDynamic ? (
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  aria-label={m.agent_editors_more_actions_for_name({ name: job.name }, { locale })}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <MoreHorizontal aria-hidden="true" className="size-3.5" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onClick={() => openModal(job)}>
                {m.agent_editors_edit({}, { locale })}
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => setDeletingJob(job)} variant="destructive">
                {m.agent_editors_delete({}, { locale })}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        ) : null}
      </div>
    </li>
  );
}

function ScheduleDetails({
  job,
  schedules,
}: {
  job: AutomationJob;
  schedules: AgentInstanceSchedulesModel;
}) {
  const locale = useLocale();
  const badge =
    job.delivery_mode === "act"
      ? automationRunBadge(job, locale)
      : automationReadStatusBadge(job.last_read_status, locale);
  const nextRunAt = job.scheduler?.next_run_at ?? job.next_run;
  const zone = job.schedule?.timezone?.trim() || schedules.timeZone;
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-0.5">
      <div className="flex flex-wrap items-center gap-2">
        <span className="truncate text-body font-medium text-fg">{job.name}</span>
        {badge ? (
          <Pill data-testid={`check-in-schedule-status-${job.id}`} size="xs" tone={badge.tone}>
            {badge.label}
          </Pill>
        ) : null}
        <Pill size="xs" tone="neutral">
          {job.delivery_mode === "act"
            ? m.agent_editors_routine_act({}, { locale })
            : job.delivery_mode === "report_always"
              ? m.agent_editors_routine_report({}, { locale })
              : m.agent_editors_routine_check({}, { locale })}
        </Pill>
      </div>
      <span className="truncate text-eyebrow text-subtle">
        {formatJobCadence(job, schedules.timeZone, locale)}
        {zone ? ` · ${zone}` : ""}
        {nextRunAt && job.enabled ? (
          <>
            {m.agent_editors_next({}, { locale })}
            <Time iso={nextRunAt} />
          </>
        ) : null}
      </span>
    </div>
  );
}

function ScheduleEvents({ schedules }: { schedules: AgentInstanceSchedulesModel }) {
  const locale = useLocale();
  return (
    <>
      {schedules.events.length > 0 ? (
        <section
          className="border-t border-line-soft pt-3"
          aria-label={m.agent_editors_routine_events({}, { locale })}
        >
          <h4 className="text-small-body font-medium text-fg">
            {m.agent_editors_routine_events({}, { locale })}
          </h4>
          <p className="text-small-body text-subtle">
            {m.agent_editors_routine_event_reason({}, { locale })}
          </p>
          <ul className="divide-y divide-line-soft">
            {schedules.events.map(event => (
              <li
                key={event.id}
                className="flex flex-wrap items-center justify-between gap-2 py-2 text-body text-fg"
              >
                {event.name}
                <span className="text-small-body text-subtle">{event.event}</span>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      {schedules.eventError ? (
        <Button type="button" size="sm" variant="secondary" onClick={schedules.retryEvents}>
          {m.agent_editors_routine_retry_events({}, { locale })}
        </Button>
      ) : schedules.hasMoreEvents ? (
        <Button
          type="button"
          size="sm"
          variant="secondary"
          disabled={schedules.loadingEvents}
          onClick={schedules.loadMoreEvents}
        >
          {m.agent_editors_routine_more_events({}, { locale })}
        </Button>
      ) : null}
      {schedules.hasNextPage ? (
        <div className="flex justify-center pt-1">
          <Button
            data-testid="check-in-schedules-load-more"
            disabled={schedules.isFetchingNextPage}
            onClick={schedules.loadMore}
            size="xs"
            type="button"
            variant="secondary"
          >
            {schedules.isFetchingNextPage
              ? m.agent_editors_loading_more({}, { locale })
              : m.agent_editors_load_more_schedules({}, { locale })}
          </Button>
        </div>
      ) : null}
    </>
  );
}

function DeleteScheduleDialog({
  schedules,
  deletingJob,
  onClose,
}: {
  schedules: AgentInstanceSchedulesModel;
  deletingJob: AutomationJob | null;
  onClose: () => void;
}) {
  const locale = useLocale();
  const handleDelete = async () => {
    if (!deletingJob) return;
    try {
      await schedules.remove(deletingJob);
      onClose();
    } catch (error) {
      toast.error(
        error instanceof Error
          ? error.message
          : m.agent_editors_couldnt_delete_schedule({}, { locale })
      );
    }
  };

  return (
    <ConfirmDialog
      cancelLabel={m.agent_editors_cancel({}, { locale })}
      confirmLabel={
        schedules.deleting
          ? m.agent_editors_deleting({}, { locale })
          : m.agent_editors_delete_schedule({}, { locale })
      }
      isPending={schedules.deleting}
      description={
        deletingJob
          ? m.agent_editors_this_stops_name_from_firing_past_check_ins(
              { name: deletingJob.name },
              { locale }
            )
          : ""
      }
      onConfirm={() => void handleDelete()}
      onOpenChange={open => {
        if (!open) onClose();
      }}
      open={deletingJob !== null}
      title={m.agent_editors_delete_schedule_9({}, { locale })}
      tone="destructive"
    />
  );
}
