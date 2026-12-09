import { Ban, Pencil, Redo2, ShieldAlert } from "@compozy/ui/icons";

import {
  Button,
  Eyebrow,
  formatRelativeTime,
  ListingRow,
  Pill,
  ScrollArea,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  StateGlyph,
} from "@compozy/ui";

import type { LoopNodeVerb } from "../../../lib/loop-node-controls";
import type { LoopNodeLifecycle } from "../../../lib/loop-node-lifecycle";
import { quarantineEntryNeedsWatchAmend } from "../../../lib/loop-quarantine-entry";
import {
  quarantineReasonCopy,
  type QuarantineCauseGroup,
} from "../../../lib/loop-quarantine-recovery";
import type { LoopQuarantineGroupAction } from "./loop-quarantine-rows";

interface LoopQuarantineGroupViewProps {
  group: QuarantineCauseGroup;
  runEnded: boolean;
  isPending?: boolean;
  onVerb: (verb: LoopNodeVerb, node: LoopNodeLifecycle) => void;
  onAmendWatch?: (node: LoopNodeLifecycle) => void;
  onGroupAction?: (request: LoopQuarantineGroupAction) => void;
  onInspectNode?: (nodeId: string) => void;
}

function resolveNodeRowPresentation(node: LoopNodeLifecycle, isWatchReason: boolean) {
  const needsAmend = quarantineEntryNeedsWatchAmend(node.quarantineEntry);
  const amendedEvent = node.quarantineEntry?.watchAmendment?.events[0];
  const statusText = needsAmend ? "Needs change" : isWatchReason ? "Changed" : "Needs a decision";
  const statusTone: "warning" | "info" = needsAmend
    ? "warning"
    : isWatchReason
      ? "info"
      : "warning";
  const description = amendedEvent
    ? `Updated to ${amendedEvent.kind}${amendedEvent.filter ? ` · ${amendedEvent.filter}` : ""}`
    : node.quarantinedAt
      ? `Waiting since ${formatRelativeTime(node.quarantinedAt)}`
      : `Round ${node.generation}`;
  return { needsAmend, statusText, statusTone, description };
}

function QuarantineGroupNodeActions({
  node,
  isWatchReason,
  needsAmend,
  isPending,
  onAmendWatch,
  onVerb,
}: {
  node: LoopNodeLifecycle;
  isWatchReason: boolean;
  needsAmend: boolean;
  isPending: boolean;
  onAmendWatch?: (node: LoopNodeLifecycle) => void;
  onVerb: (verb: LoopNodeVerb, node: LoopNodeLifecycle) => void;
}) {
  return (
    <span className="flex items-center gap-1.5">
      {isWatchReason && onAmendWatch ? (
        <Button
          data-testid={`loop-quarantine-step-amend-${node.nodeId}`}
          disabled={isPending}
          onClick={() => onAmendWatch(node)}
          size="xs"
          type="button"
          variant={needsAmend ? "primary" : "secondary"}
        >
          <Pencil aria-hidden="true" className="size-3" />
          {needsAmend ? "Change…" : "Edit…"}
        </Button>
      ) : null}
      {!needsAmend ? (
        <Button
          data-testid={`loop-quarantine-step-retry-${node.nodeId}`}
          disabled={isPending}
          onClick={() => onVerb("requeue", node)}
          size="xs"
          type="button"
          variant="secondary"
        >
          <Redo2 aria-hidden="true" className="size-3" />
          Retry…
        </Button>
      ) : null}
      <Button
        aria-label={`Cancel ${node.label}`}
        data-testid={`loop-quarantine-step-cancel-${node.nodeId}`}
        disabled={isPending}
        onClick={() => onVerb("cancel", node)}
        size="xs"
        type="button"
        variant="ghost"
      >
        <Ban aria-hidden="true" className="size-3" />
      </Button>
    </span>
  );
}

function QuarantineGroupNodeRow({
  node,
  isWatchReason,
  runEnded,
  isPending,
  onAmendWatch,
  onInspectNode,
  onVerb,
}: {
  node: LoopNodeLifecycle;
  isWatchReason: boolean;
  runEnded: boolean;
  isPending: boolean;
  onAmendWatch?: (node: LoopNodeLifecycle) => void;
  onInspectNode?: (nodeId: string) => void;
  onVerb: (verb: LoopNodeVerb, node: LoopNodeLifecycle) => void;
}) {
  const view = resolveNodeRowPresentation(node, isWatchReason);

  return (
    <ListingRow data-testid={`loop-quarantine-group-node-${node.nodeId}`} interactive={false}>
      <ListingRow.Icon>
        <StateGlyph state="attention" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <div className="flex flex-wrap items-center gap-2">
          {onInspectNode ? (
            <button
              className="truncate text-left font-medium text-fg-strong hover:underline focus-visible:outline-none focus-visible:underline"
              onClick={() => onInspectNode(node.nodeId)}
              type="button"
            >
              {node.label}
            </button>
          ) : (
            <ListingRow.Title>{node.label}</ListingRow.Title>
          )}
          <Pill size="xs" tone={view.statusTone}>
            {view.statusText}
          </Pill>
        </div>
        <ListingRow.Description>{view.description}</ListingRow.Description>
      </ListingRow.Main>
      {!runEnded ? (
        <ListingRow.Trail>
          <QuarantineGroupNodeActions
            isPending={isPending}
            isWatchReason={isWatchReason}
            needsAmend={view.needsAmend}
            node={node}
            onAmendWatch={onAmendWatch}
            onVerb={onVerb}
          />
        </ListingRow.Trail>
      ) : null}
    </ListingRow>
  );
}

function resolveGroupFooterFlags(group: QuarantineCauseGroup) {
  const count = group.nodes.length;
  const partialChanged = group.isWatchReason && group.changedCount > 0 && group.leftCount > 0;
  return {
    countText: `${count} ${count === 1 ? "step" : "steps"} in this group`,
    showAmendAll: group.isWatchReason && group.leftCount > 0,
    amendAllLabel: partialChanged ? `Change the ${group.leftCount} left…` : "Change all…",
    amendAllVariant: (partialChanged ? "secondary" : "primary") as "secondary" | "primary",
    showRetryAll: !group.isWatchReason || group.changedCount > 0,
    retryAllLabel: partialChanged ? `Retry the ${group.changedCount} changed…` : "Retry all…",
  };
}

function QuarantineGroupFooter({
  group,
  runEnded,
  isPending,
  onGroupAction,
}: {
  group: QuarantineCauseGroup;
  runEnded: boolean;
  isPending: boolean;
  onGroupAction?: (request: LoopQuarantineGroupAction) => void;
}) {
  const flags = resolveGroupFooterFlags(group);

  return (
    <SheetFooter className="flex-row flex-wrap items-center justify-between gap-2 border-t border-line px-5 py-3">
      <span className="text-small-body text-muted-foreground" data-testid="loop-quarantine-foot">
        {runEnded ? "This run has ended. These records stay readable." : flags.countText}
      </span>
      {!runEnded && onGroupAction ? (
        <span className="flex shrink-0 flex-wrap items-center gap-2">
          <Button
            data-testid="loop-quarantine-group-cancel-all"
            disabled={isPending}
            onClick={() => onGroupAction({ action: "cancel", group })}
            size="sm"
            type="button"
            variant="secondary"
          >
            <Ban aria-hidden="true" className="size-3.5" />
            Cancel all…
          </Button>
          {flags.showAmendAll ? (
            <Button
              data-testid="loop-quarantine-group-amend-all"
              disabled={isPending}
              onClick={() => onGroupAction({ action: "amend", group })}
              size="sm"
              type="button"
              variant={flags.amendAllVariant}
            >
              <Pencil aria-hidden="true" className="size-3.5" />
              {flags.amendAllLabel}
            </Button>
          ) : null}
          {flags.showRetryAll ? (
            <Button
              data-testid="loop-quarantine-group-retry-all"
              disabled={isPending}
              onClick={() => onGroupAction({ action: "requeue", group })}
              size="sm"
              type="button"
              variant="primary"
            >
              {flags.retryAllLabel}
            </Button>
          ) : null}
        </span>
      ) : null}
    </SheetFooter>
  );
}

/**
 * Multi-step cause view rendered inside `LoopQuarantineSheet` when reviewing a grouped cause.
 * Lists every step in the group with per-step Cancel / Change / Retry and footer bulk actions.
 */
export function LoopQuarantineGroupView({
  group,
  runEnded,
  isPending = false,
  onVerb,
  onAmendWatch,
  onGroupAction,
  onInspectNode,
}: LoopQuarantineGroupViewProps) {
  const copy = quarantineReasonCopy(group.reason, group.nodes.length, group.singleNode?.label);

  return (
    <>
      <SheetHeader className="gap-2 border-b border-line px-5 py-4">
        <div className="flex items-start gap-3">
          <span
            aria-hidden="true"
            className="mt-0.5 inline-flex size-9 shrink-0 items-center justify-center rounded-md bg-warning-tint text-warning ring-1 ring-warning/24 ring-inset"
          >
            <ShieldAlert className="size-4" />
          </span>
          <div className="min-w-0">
            <Eyebrow className="text-warning">Needs a decision</Eyebrow>
            <SheetTitle className="mt-0.5">{copy.title}</SheetTitle>
            <SheetDescription className="mt-1">{copy.detail}</SheetDescription>
          </div>
        </div>
      </SheetHeader>
      <ScrollArea className="min-h-0 flex-1">
        <div className="divide-y divide-line-soft" data-testid="loop-quarantine-group-list">
          {group.nodes.map(node => (
            <QuarantineGroupNodeRow
              isPending={isPending}
              isWatchReason={group.isWatchReason}
              key={`${node.nodeId}:${node.itemIndex ?? "single"}`}
              node={node}
              onAmendWatch={onAmendWatch}
              onInspectNode={onInspectNode}
              onVerb={onVerb}
              runEnded={runEnded}
            />
          ))}
        </div>
      </ScrollArea>
      <QuarantineGroupFooter
        group={group}
        isPending={isPending}
        onGroupAction={onGroupAction}
        runEnded={runEnded}
      />
    </>
  );
}
