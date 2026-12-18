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
  Switch,
  Time,
  toast,
} from "@compozy/ui";

import { automationReadStatusBadge, type AutomationJob } from "@/systems/automation";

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
  const [modalState, setModalState] = useState<
    | { open: false }
    | { open: true; mode: "create"; draft: AgentScheduleDraft }
    | { open: true; mode: "edit"; job: AutomationJob; draft: AgentScheduleDraft }
  >({ open: false });
  const [deletingJob, setDeletingJob] = useState<AutomationJob | null>(null);

  const openModal = (job?: AutomationJob) => {
    setModalState(
      job
        ? { open: true, mode: "edit", job, draft: scheduleDraftFromJob(job, defaultTimezone) }
        : { open: true, mode: "create", draft: createBlankScheduleDraft(defaultTimezone) }
    );
  };

  const handleToggle = async (job: AutomationJob, checked: boolean) => {
    try {
      await schedules.toggleEnabled(job, checked);
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "Couldn't update schedule.");
    }
  };

  const handleDelete = async () => {
    if (!deletingJob) return;
    try {
      await schedules.remove(deletingJob);
      setDeletingJob(null);
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "Couldn't delete schedule.");
    }
  };

  return (
    <EditorCard className="gap-4">
      <div
        className="flex flex-wrap items-center justify-between gap-2"
        data-testid="active-schedules-card"
      >
        <FieldHeader>
          <h3 className="text-item-title font-medium text-fg-strong">Schedules &amp; watches</h3>
          <HelpTip label="About schedules and watches">
            Timed checks and briefings that verify connected apps even when local files did not
            change.
          </HelpTip>
        </FieldHeader>
        <Button
          disabled={readOnly}
          onClick={() => openModal()}
          size="sm"
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" className="size-3.5" />
          Add schedule
        </Button>
      </div>

      {schedules.isError ? (
        <div className="flex items-center justify-between gap-2 rounded-md bg-sunken px-3.5 py-2.5 text-small-body text-muted-foreground">
          <span>Couldn&apos;t load schedules for this agent.</span>
          <Button onClick={schedules.refetch} size="xs" type="button" variant="secondary">
            Retry
          </Button>
        </div>
      ) : schedules.jobs.length === 0 ? (
        <Empty
          action={
            <Button disabled={readOnly} onClick={() => openModal()} size="sm" type="button">
              <Plus aria-hidden="true" className="size-3.5" />
              Add schedule
            </Button>
          }
          description="Add a deadline check, interval watch, or morning briefing."
          fill={false}
          icon={Clock3}
          size="compact"
          title="No schedules yet"
        />
      ) : (
        <ul
          aria-label="Scheduled responsibilities"
          className="flex flex-col divide-y divide-line-soft"
        >
          {schedules.jobs.map(job => {
            const readBadge = automationReadStatusBadge(job.last_read_status);
            const nextRunAt = job.scheduler?.next_run_at ?? job.next_run;
            const zone = job.schedule?.timezone?.trim() || defaultTimezone;
            const isDynamic = job.source === "dynamic";
            return (
              <li
                className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0"
                data-testid={`check-in-schedule-row-${job.id}`}
                key={job.id}
              >
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate text-body font-medium text-fg">{job.name}</span>
                    {readBadge ? (
                      <Pill
                        data-testid={`check-in-schedule-status-${job.id}`}
                        size="xs"
                        tone={readBadge.tone}
                      >
                        {readBadge.label}
                      </Pill>
                    ) : null}
                    {job.delivery_mode === "report_always" ? (
                      <Pill size="xs" tone="neutral">
                        Always brief
                      </Pill>
                    ) : null}
                  </div>
                  <span className="truncate text-eyebrow text-subtle">
                    {formatJobCadence(job)}
                    {zone ? ` · ${zone}` : ""}
                    {nextRunAt && job.enabled ? (
                      <>
                        {" · Next "}
                        <Time iso={nextRunAt} />
                      </>
                    ) : null}
                  </span>
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  <Button
                    onClick={() => onPreviewJob(job)}
                    size="xs"
                    type="button"
                    variant="secondary"
                  >
                    <Eye aria-hidden="true" className="size-3" />
                    Preview read
                  </Button>
                  <Switch
                    aria-label={`Enable ${job.name}`}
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
                            aria-label={`More actions for ${job.name}`}
                            size="icon-xs"
                            type="button"
                            variant="quiet"
                          />
                        }
                      >
                        <MoreHorizontal aria-hidden="true" className="size-3.5" />
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuItem onClick={() => openModal(job)}>Edit</DropdownMenuItem>
                        <DropdownMenuItem onClick={() => setDeletingJob(job)} variant="destructive">
                          Delete
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  ) : null}
                </div>
              </li>
            );
          })}
        </ul>
      )}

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
            {schedules.isFetchingNextPage ? "Loading more…" : "Load more schedules"}
          </Button>
        </div>
      ) : null}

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

      <ConfirmDialog
        cancelLabel="Cancel"
        confirmLabel={schedules.deleting ? "Deleting…" : "Delete schedule"}
        isPending={schedules.deleting}
        description={
          deletingJob
            ? `This stops "${deletingJob.name}" from firing. Past check-ins stay in history.`
            : ""
        }
        onConfirm={() => void handleDelete()}
        onOpenChange={open => {
          if (!open) setDeletingJob(null);
        }}
        open={deletingJob !== null}
        title="Delete schedule?"
        tone="destructive"
      />
    </EditorCard>
  );
}
