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
  const count = group.nodes.length;
  const copy = quarantineReasonCopy(group.reason, count, group.singleNode?.label);
  const partialChanged = group.isWatchReason && group.changedCount > 0 && group.leftCount > 0;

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
          {group.nodes.map(node => {
            const needsAmend = quarantineEntryNeedsWatchAmend(node.quarantineEntry);
            const amendedEvent = node.quarantineEntry?.watchAmendment?.events[0];
            const statusText = needsAmend
              ? "Needs change"
              : group.isWatchReason
                ? "Changed"
                : "Needs a decision";
            const statusTone = needsAmend ? "warning" : group.isWatchReason ? "info" : "warning";
            return (
              <ListingRow
                data-testid={`loop-quarantine-group-node-${node.nodeId}`}
                interactive={false}
                key={`${node.nodeId}:${node.itemIndex ?? "single"}`}
              >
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
                    <Pill size="xs" tone={statusTone}>
                      {statusText}
                    </Pill>
                  </div>
                  <ListingRow.Description>
                    {amendedEvent
                      ? `Updated to ${amendedEvent.kind}${amendedEvent.filter ? ` · ${amendedEvent.filter}` : ""}`
                      : node.quarantinedAt
                        ? `Waiting since ${formatRelativeTime(node.quarantinedAt)}`
                        : `Round ${node.generation}`}
                  </ListingRow.Description>
                </ListingRow.Main>
                {!runEnded ? (
                  <ListingRow.Trail>
                    <span className="flex items-center gap-1.5">
                      {group.isWatchReason && onAmendWatch ? (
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
                  </ListingRow.Trail>
                ) : null}
              </ListingRow>
            );
          })}
        </div>
      </ScrollArea>
      <SheetFooter className="flex-row flex-wrap items-center justify-between gap-2 border-t border-line px-5 py-3">
        <span className="text-small-body text-muted-foreground" data-testid="loop-quarantine-foot">
          {runEnded
            ? "This run has ended. These records stay readable."
            : `${count} ${count === 1 ? "step" : "steps"} in this group`}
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
            {group.isWatchReason && group.leftCount > 0 ? (
              <Button
                data-testid="loop-quarantine-group-amend-all"
                disabled={isPending}
                onClick={() => onGroupAction({ action: "amend", group })}
                size="sm"
                type="button"
                variant={partialChanged ? "secondary" : "primary"}
              >
                <Pencil aria-hidden="true" className="size-3.5" />
                {partialChanged ? `Change the ${group.leftCount} left…` : "Change all…"}
              </Button>
            ) : null}
            {!group.isWatchReason || group.changedCount > 0 ? (
              <Button
                data-testid="loop-quarantine-group-retry-all"
                disabled={isPending}
                onClick={() => onGroupAction({ action: "requeue", group })}
                size="sm"
                type="button"
                variant="primary"
              >
                {partialChanged ? `Retry the ${group.changedCount} changed…` : "Retry all…"}
              </Button>
            ) : null}
          </span>
        ) : null}
      </SheetFooter>
    </>
  );
}
