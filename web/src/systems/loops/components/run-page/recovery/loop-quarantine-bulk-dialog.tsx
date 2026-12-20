import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Ban, Pencil, Redo2 } from "@compozy/ui/icons";

import { ConfirmDialog, Label, Textarea } from "@compozy/ui";

import type { LoopDefinition, LoopWatchEventOverride, LoopWatchEventsState } from "../../../types";
import type { LoopNodeLifecycle } from "../../../lib/loop-node-lifecycle";
import {
  composeWatchFilter,
  extractNodeWatchContext,
  prefillWatchFilter,
  validateWatchAmendDraft,
  type BulkQuarantineAction,
  type NodeWatchContext,
  type QuarantineCauseGroup,
  type WatchFilterPrefill,
} from "../../../lib/loop-quarantine-recovery";
import { LoopWatchEventField, LoopWatchFilterField } from "./loop-watch-event-field";

export type LoopQuarantineDialogRequest =
  | { kind: "bulk"; action: BulkQuarantineAction; group: QuarantineCauseGroup }
  | { kind: "single-amend"; node: LoopNodeLifecycle };

interface LoopQuarantineBulkDialogProps {
  request: LoopQuarantineDialogRequest | null;
  definition?: LoopDefinition;
  watchEvents?: LoopWatchEventsState | null;
  isPending?: boolean;
  error?: string;
  onOpenChange: (open: boolean) => void;
  onConfirmBulkReason: (
    action: "requeue" | "cancel",
    reason: string,
    note?: string
  ) => void | Promise<void>;
  onConfirmBulkAmend: (
    reason: string,
    events: LoopWatchEventOverride[],
    note?: string
  ) => void | Promise<void>;
  onConfirmSingleAmend: (
    node: LoopNodeLifecycle,
    events: LoopWatchEventOverride[],
    note?: string
  ) => void | Promise<void>;
}

const DIALOG_WIDTH = { className: "sm:max-w-(--width-modal-sm)" };

type LoopQuarantineAmendRequest =
  | { kind: "bulk"; action: "amend"; group: QuarantineCauseGroup }
  | { kind: "single-amend"; node: LoopNodeLifecycle };

interface WatchAmendDraft {
  eventKind: string;
  isTechnicalEvent: boolean;
  filterLiteral: string;
  customFilter: string;
  useCustomFilter: boolean;
}

const EMPTY_WATCH_CONTEXT: NodeWatchContext = {
  isWaitNode: false,
  savedKind: "",
  savedFilter: "",
  amendedKind: null,
  amendedFilter: null,
  suggestedKind: "loop.execution.completed",
  suggestedField: "event.execution_id",
};

function resolveAmendDialogSetup(
  request: LoopQuarantineAmendRequest,
  definition: LoopDefinition | undefined,
  watchEvents: LoopWatchEventsState | null | undefined,
  locale = getLocale()
): {
  reason: string;
  isFieldReason: boolean;
  watchContext: NodeWatchContext;
  prefill: WatchFilterPrefill;
  title: string;
  description: string;
  confirmLabel: string;
} {
  const sampleNode = request.kind === "single-amend" ? request.node : request.group.nodes[0];
  const reason =
    request.kind === "single-amend"
      ? (request.node.quarantineEntry?.reason ?? "retired_watch_event")
      : request.group.reason;
  const isFieldReason = reason === "retired_watch_field";
  const watchContext = sampleNode
    ? extractNodeWatchContext(definition, sampleNode, watchEvents)
    : EMPTY_WATCH_CONTEXT;
  const prefill = prefillWatchFilter(watchContext.savedFilter, sampleNode?.quarantineEntry?.target);

  const isBulk = request.kind === "bulk";
  const leftCount = isBulk ? request.group.leftCount || request.group.nodes.length : 1;
  const title = isBulk
    ? isFieldReason
      ? m.loops_update_the_filter_for_leftcount_value(
          {
            leftCount,
            value: leftCount === 1 ? m.loops_step({}, { locale }) : m.loops_steps({}, { locale }),
          },
          { locale }
        )
      : m.loops_choose_what_leftcount_value_for(
          {
            leftCount,
            value:
              leftCount === 1
                ? m.loops_step_waits({}, { locale })
                : m.loops_steps_wait({}, { locale }),
          },
          { locale }
        )
    : isFieldReason
      ? m.loops_update_the_filter_for_label({ label: request.node.label }, { locale })
      : m.loops_choose_what_label_waits_for({ label: request.node.label }, { locale });
  const description = isFieldReason
    ? m.loops_the_retired_task_field_is_replaced_for_you({}, { locale })
    : m.loops_pick_the_event_these_steps_should_listen_for({}, { locale });

  return {
    reason,
    isFieldReason,
    watchContext,
    prefill,
    title,
    description,
    confirmLabel: isBulk
      ? m.loops_save_changes({}, { locale })
      : m.loops_save_change({}, { locale }),
  };
}

function createInitialAmendDraft(
  watchContext: NodeWatchContext,
  prefill: WatchFilterPrefill,
  isFieldReason: boolean
): WatchAmendDraft {
  const eventKind = watchContext.amendedKind
    ? watchContext.amendedKind
    : isFieldReason && watchContext.savedKind !== ""
      ? watchContext.savedKind
      : watchContext.suggestedKind;
  return {
    eventKind,
    isTechnicalEvent: false,
    filterLiteral: prefill.literal,
    customFilter: isFieldReason ? "" : (watchContext.amendedFilter ?? ""),
    useCustomFilter: !isFieldReason,
  };
}

function buildWatchOverride(
  draft: WatchAmendDraft,
  resolvedFilter: string
): LoopWatchEventOverride {
  const kind = draft.eventKind.trim();
  return resolvedFilter === "" ? { kind } : { kind, filter: resolvedFilter };
}

function buildReasonConfirmModel(
  action: "requeue" | "cancel",
  group: QuarantineCauseGroup,
  locale = getLocale()
) {
  const isCancel = action === "cancel";
  const count = group.nodes.length;
  const targetCount =
    !isCancel && group.isWatchReason && group.changedCount > 0 ? group.changedCount : count;
  const partialRetry =
    !isCancel && group.isWatchReason && group.changedCount > 0 && group.leftCount > 0;
  const title = isCancel
    ? m.loops_cancel_count_value(
        {
          count,
          value: count === 1 ? m.loops_step({}, { locale }) : m.loops_steps({}, { locale }),
        },
        { locale }
      )
    : partialRetry
      ? m.loops_retry_the_targetcount_changed_value(
          {
            targetCount,
            value: targetCount === 1 ? m.loops_step({}, { locale }) : m.loops_steps({}, { locale }),
          },
          { locale }
        )
      : m.loops_retry_count_value(
          {
            count,
            value: count === 1 ? m.loops_step({}, { locale }) : m.loops_steps({}, { locale }),
          },
          { locale }
        );
  const description = isCancel
    ? m.loops_these_steps_close_immediately_and_wont_run_again({}, { locale })
    : partialRetry
      ? m.loops_the_targetcount_updated_value_again_the_leftcount_still(
          {
            targetCount,
            value:
              targetCount === 1
                ? m.loops_step_runs({}, { locale })
                : m.loops_steps_run({}, { locale }),
            leftCount: group.leftCount,
          },
          { locale }
        )
      : m.loops_each_step_leaves_the_decision_queue_and_runs({}, { locale });
  const confirmLabel = isCancel
    ? m.loops_cancel_all_2({}, { locale })
    : partialRetry
      ? m.loops_retry_the_targetcount_changed({ targetCount }, { locale })
      : m.loops_retry_all_2({}, { locale });

  return {
    isCancel,
    title,
    description,
    confirmLabel,
    eyebrow: isCancel ? m.loops_cancel_steps({}, { locale }) : m.loops_retry_steps({}, { locale }),
    icon: isCancel ? Ban : Redo2,
    iconTone: (isCancel ? "destructive" : "brand") as "destructive" | "brand",
    tone: (isCancel ? "destructive" : "brand") as "destructive" | "brand",
  };
}

/**
 * Confirm & watch-amend dialog for grouped quarantine causes and single-step watch recovery.
 */
export function LoopQuarantineBulkDialog({ request, ...props }: LoopQuarantineBulkDialogProps) {
  if (!request) return null;
  if (request.kind === "single-amend") {
    return (
      <LoopQuarantineAmendDialog
        key={`single:${request.node.nodeId}:${request.node.revision}`}
        request={request}
        {...props}
      />
    );
  }
  if (request.action === "amend") {
    const amendRequest: LoopQuarantineAmendRequest = {
      kind: "bulk",
      action: "amend",
      group: request.group,
    };
    return (
      <LoopQuarantineAmendDialog
        key={`bulk:amend:${request.group.reason}:${request.group.nodes.length}:${request.group.changedCount}`}
        request={amendRequest}
        {...props}
      />
    );
  }
  const key = `bulk:${request.action}:${request.group.reason}:${request.group.nodes.length}:${request.group.changedCount}`;
  return (
    <LoopQuarantineReasonConfirmDialog
      action={request.action}
      error={props.error}
      group={request.group}
      isPending={props.isPending}
      key={key}
      onConfirmBulkReason={props.onConfirmBulkReason}
      onOpenChange={props.onOpenChange}
    />
  );
}

function LoopQuarantineAmendDialog({
  request,
  definition,
  watchEvents,
  isPending = false,
  error,
  onOpenChange,
  onConfirmBulkAmend,
  onConfirmSingleAmend,
}: Omit<LoopQuarantineBulkDialogProps, "request" | "onConfirmBulkReason"> & {
  request: LoopQuarantineAmendRequest;
}) {
  const locale = useLocale();

  const setup = resolveAmendDialogSetup(request, definition, watchEvents, locale);
  const [draft, setDraft] = useState<WatchAmendDraft>(() =>
    createInitialAmendDraft(setup.watchContext, setup.prefill, setup.isFieldReason)
  );

  const resolvedFilter = setup.isFieldReason
    ? composeWatchFilter(
        setup.prefill.field,
        setup.prefill.operator,
        draft.filterLiteral,
        draft.customFilter,
        draft.useCustomFilter
      )
    : draft.customFilter.trim();
  const validation = validateWatchAmendDraft(
    {
      reason: setup.reason,
      kind: draft.eventKind,
      filter: resolvedFilter,
      savedKind: setup.watchContext.savedKind,
      savedFilter: setup.watchContext.savedFilter,
      literal: draft.filterLiteral,
      useCustomFilter: draft.useCustomFilter,
    },
    locale
  );

  return (
    <ConfirmDialog
      body={
        <div className="flex flex-col gap-3">
          <LoopWatchEventField
            disabled={isPending}
            id="loop-quarantine-watch-event"
            isTechnical={draft.isTechnicalEvent}
            onChange={eventKind => setDraft(prev => ({ ...prev, eventKind }))}
            onToggleTechnical={isTechnicalEvent =>
              setDraft(prev => ({ ...prev, isTechnicalEvent }))
            }
            savedKind={setup.watchContext.savedKind}
            value={draft.eventKind}
          />
          <LoopWatchFilterField
            customFilter={draft.customFilter}
            disabled={isPending}
            field={setup.prefill.field}
            id="loop-quarantine-watch-filter"
            literal={draft.filterLiteral}
            onCustomFilterChange={customFilter => setDraft(prev => ({ ...prev, customFilter }))}
            onLiteralChange={filterLiteral => setDraft(prev => ({ ...prev, filterLiteral }))}
            onToggleCustom={useCustomFilter => setDraft(prev => ({ ...prev, useCustomFilter }))}
            operator={setup.prefill.operator}
            required={setup.isFieldReason}
            savedFilter={setup.watchContext.savedFilter}
            useCustom={draft.useCustomFilter}
          />
          {!validation.ok ? (
            <p
              className="text-form-hint text-warning"
              data-testid="loop-quarantine-amend-validation"
              role="status"
            >
              {validation.error}
            </p>
          ) : null}
        </div>
      }
      cancelLabel={m.loops_cancel_2({}, { locale })}
      confirmButtonProps={{
        "data-testid": "loop-quarantine-bulk-confirm",
        disabled: isPending || !validation.ok,
      }}
      confirmLabel={setup.confirmLabel}
      contentProps={{ "data-testid": "loop-quarantine-bulk-dialog", ...DIALOG_WIDTH }}
      description={setup.description}
      error={error}
      eyebrow={m.loops_needs_a_decision_2({}, { locale })}
      icon={Pencil}
      iconTone="warning"
      isPending={isPending}
      onConfirm={() => {
        const override = buildWatchOverride(draft, resolvedFilter);
        if (request.kind === "single-amend") {
          return onConfirmSingleAmend(request.node, [override]);
        }
        return onConfirmBulkAmend(setup.reason, [override]);
      }}
      onOpenChange={onOpenChange}
      open
      title={setup.title}
      tone="brand"
    />
  );
}

function LoopQuarantineReasonConfirmDialog({
  action,
  group,
  isPending = false,
  error,
  onOpenChange,
  onConfirmBulkReason,
}: {
  action: "requeue" | "cancel";
  group: QuarantineCauseGroup;
  isPending?: boolean;
  error?: string;
  onOpenChange: (open: boolean) => void;
  onConfirmBulkReason: (
    action: "requeue" | "cancel",
    reason: string,
    note?: string
  ) => void | Promise<void>;
}) {
  const locale = useLocale();

  const [note, setNote] = useState("");
  const model = buildReasonConfirmModel(action, group, locale);
  const confirmButtonProps = model.isCancel
    ? {
        "data-testid": "loop-quarantine-bulk-confirm",
        disabled: isPending,
        variant: "destructive-solid" as const,
      }
    : { "data-testid": "loop-quarantine-bulk-confirm", disabled: isPending };

  return (
    <ConfirmDialog
      body={
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="loop-quarantine-bulk-note">
            {m.loops_note({}, { locale })}{" "}
            <span className="text-muted-foreground">{m.loops_optional({}, { locale })}</span>
          </Label>
          <Textarea
            data-testid="loop-quarantine-bulk-note"
            id="loop-quarantine-bulk-note"
            onChange={event => setNote(event.target.value)}
            rows={2}
            value={note}
          />
        </div>
      }
      cancelLabel={m.loops_keep_waiting({}, { locale })}
      confirmButtonProps={confirmButtonProps}
      confirmLabel={model.confirmLabel}
      contentProps={{ "data-testid": "loop-quarantine-bulk-dialog", ...DIALOG_WIDTH }}
      description={model.description}
      error={error}
      eyebrow={model.eyebrow}
      icon={model.icon}
      iconTone={model.iconTone}
      isPending={isPending}
      onConfirm={() => onConfirmBulkReason(action, group.reason, note)}
      onOpenChange={onOpenChange}
      open
      title={model.title}
      tone={model.tone}
    />
  );
}
