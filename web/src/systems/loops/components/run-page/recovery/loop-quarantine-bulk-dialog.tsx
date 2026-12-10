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
  watchEvents: LoopWatchEventsState | null | undefined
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
      ? `Update the filter for ${leftCount} ${leftCount === 1 ? "step" : "steps"}?`
      : `Choose what ${leftCount} ${leftCount === 1 ? "step waits" : "steps wait"} for`
    : isFieldReason
      ? `Update the filter for ${request.node.label}?`
      : `Choose what ${request.node.label} waits for`;
  const description = isFieldReason
    ? "The retired task field is replaced for you. Enter the execution ID this step should match, then save before retrying."
    : "Pick the event these steps should listen for. Saving updates them so you can retry them.";

  return {
    reason,
    isFieldReason,
    watchContext,
    prefill,
    title,
    description,
    confirmLabel: isBulk ? "Save changes" : "Save change",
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

function buildReasonConfirmModel(action: "requeue" | "cancel", group: QuarantineCauseGroup) {
  const isCancel = action === "cancel";
  const count = group.nodes.length;
  const targetCount =
    !isCancel && group.isWatchReason && group.changedCount > 0 ? group.changedCount : count;
  const partialRetry =
    !isCancel && group.isWatchReason && group.changedCount > 0 && group.leftCount > 0;
  const title = isCancel
    ? `Cancel ${count} ${count === 1 ? "step" : "steps"}?`
    : partialRetry
      ? `Retry the ${targetCount} changed ${targetCount === 1 ? "step" : "steps"}?`
      : `Retry ${count} ${count === 1 ? "step" : "steps"}?`;
  const description = isCancel
    ? "These steps close immediately and won't run again. Work that already finished is kept."
    : partialRetry
      ? `The ${targetCount} updated ${targetCount === 1 ? "step runs" : "steps run"} again. The ${group.leftCount} still waiting for a change stay here.`
      : "Each step leaves the decision queue and runs again under the run's normal limits.";
  const confirmLabel = isCancel
    ? "Cancel all"
    : partialRetry
      ? `Retry the ${targetCount} changed`
      : "Retry all";

  return {
    isCancel,
    title,
    description,
    confirmLabel,
    eyebrow: isCancel ? "Cancel steps" : "Retry steps",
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
  const setup = resolveAmendDialogSetup(request, definition, watchEvents);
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
  const validation = validateWatchAmendDraft({
    reason: setup.reason,
    kind: draft.eventKind,
    filter: resolvedFilter,
    savedKind: setup.watchContext.savedKind,
    savedFilter: setup.watchContext.savedFilter,
    literal: draft.filterLiteral,
    useCustomFilter: draft.useCustomFilter,
  });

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
      cancelLabel="Cancel"
      confirmButtonProps={{
        "data-testid": "loop-quarantine-bulk-confirm",
        disabled: isPending || !validation.ok,
      }}
      confirmLabel={setup.confirmLabel}
      contentProps={{ "data-testid": "loop-quarantine-bulk-dialog", ...DIALOG_WIDTH }}
      description={setup.description}
      error={error}
      eyebrow="Needs a decision"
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
  const [note, setNote] = useState("");
  const model = buildReasonConfirmModel(action, group);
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
            Note <span className="text-muted-foreground">optional</span>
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
      cancelLabel="Keep waiting"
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
