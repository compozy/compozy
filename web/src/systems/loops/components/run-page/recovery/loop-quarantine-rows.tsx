import { Ban, MoreHorizontal, Pencil, ShieldAlert } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  formatRelativeTime,
  Pill,
  StateGlyph,
} from "@compozy/ui";

import type { LoopNodeLifecycle } from "../../../lib/loop-node-lifecycle";
import {
  partitionQuarantinedNodes,
  quarantineReasonCopy,
  type BulkQuarantineAction,
  type QuarantineCauseGroup,
} from "../../../lib/loop-quarantine-recovery";

export interface LoopQuarantineGroupAction {
  action: BulkQuarantineAction;
  group: QuarantineCauseGroup;
}

interface LoopQuarantineRowsProps {
  nodes: readonly LoopNodeLifecycle[];
  runEnded: boolean;
  hasLeadingRows: boolean;
  isPending?: boolean;
  onOpenQuarantine?: (nodeId: string) => void;
  onOpenQuarantineGroup?: (reason: string) => void;
  onGroupAction?: (request: LoopQuarantineGroupAction) => void;
  onSingleWatchAmend?: (node: LoopNodeLifecycle) => void;
  onSingleNodeVerb?: (verb: "requeue" | "cancel", node: LoopNodeLifecycle) => void;
}

function nodeRowKey(node: LoopNodeLifecycle): string {
  return `${node.nodeId}${node.itemIndex === null ? "" : `-${node.itemIndex}`}-g${node.generation}`;
}

function genericDetail(attempts: number, runEnded: boolean): string {
  const lead = attempts > 0 ? `Needs a decision after ${attempts} tries.` : "Needs a decision.";
  return runEnded ? `${lead} This run has ended.` : `${lead} Retry it once the problem is fixed.`;
}

/**
 * Renders quarantined steps inside the Needs you panel:
 * - Steps with a named cause (e.g. upgrade reasons) collapse to one row per cause,
 *   keeping the primary action and Review steps visible and moving secondary actions
 *   into a `...` menu.
 * - Generic failure-chain steps render individually in warning tone.
 */
export function LoopQuarantineRows({
  nodes,
  runEnded,
  hasLeadingRows,
  isPending = false,
  onOpenQuarantine,
  onOpenQuarantineGroup,
  onGroupAction,
  onSingleWatchAmend,
  onSingleNodeVerb,
}: LoopQuarantineRowsProps) {
  const { groups, genericNodes } = partitionQuarantinedNodes(nodes);

  return (
    <>
      {groups.map((group, index) => (
        <QuarantineCauseRow
          borderTop={hasLeadingRows || index > 0}
          group={group}
          isPending={isPending}
          key={group.reason}
          onGroupAction={onGroupAction}
          onOpenQuarantine={onOpenQuarantine}
          onOpenQuarantineGroup={onOpenQuarantineGroup}
          onSingleNodeVerb={onSingleNodeVerb}
          onSingleWatchAmend={onSingleWatchAmend}
          runEnded={runEnded}
        />
      ))}
      {genericNodes.map((node, index) => {
        const attempts = node.quarantineEntry?.attemptCount ?? 0;
        const rowKey = nodeRowKey(node);
        const borderTop = hasLeadingRows || groups.length > 0 || index > 0;
        return (
          <div
            className={`flex items-start gap-3 px-4 py-3.5 ${borderTop ? "border-t border-line-soft" : ""}`}
            data-testid={`loop-run-needs-quarantine-${rowKey}`}
            key={rowKey}
          >
            <StateGlyph className="mt-1" state="attention" />
            <div className="min-w-0 flex-1">
              <div className="text-ws-name font-medium text-fg-strong">
                {node.label} needs a decision
              </div>
              <p
                className="mt-1 max-w-[62ch] text-small-body leading-relaxed text-muted-foreground"
                data-testid={`loop-run-needs-quarantine-detail-${rowKey}`}
              >
                {genericDetail(attempts, runEnded)}
              </p>
            </div>
            <span className="flex shrink-0 items-center gap-2 pt-0.5">
              {node.quarantinedAt ? (
                <span className="font-mono text-mono-id whitespace-nowrap text-subtle">
                  {formatRelativeTime(node.quarantinedAt)}
                </span>
              ) : null}
              {onOpenQuarantine ? (
                <Button
                  className="shrink-0"
                  data-testid={`loop-run-needs-open-quarantine-${rowKey}`}
                  onClick={() => onOpenQuarantine(node.nodeId)}
                  size="sm"
                  type="button"
                  variant="secondary"
                >
                  <ShieldAlert aria-hidden="true" className="size-3.5" />
                  View details
                </Button>
              ) : null}
            </span>
          </div>
        );
      })}
    </>
  );
}

function QuarantineCauseRow({
  group,
  borderTop,
  runEnded,
  isPending,
  onOpenQuarantine,
  onOpenQuarantineGroup,
  onGroupAction,
  onSingleWatchAmend,
  onSingleNodeVerb,
}: {
  group: QuarantineCauseGroup;
  borderTop: boolean;
  runEnded: boolean;
  isPending: boolean;
  onOpenQuarantine?: (nodeId: string) => void;
  onOpenQuarantineGroup?: (reason: string) => void;
  onGroupAction?: (request: LoopQuarantineGroupAction) => void;
  onSingleWatchAmend?: (node: LoopNodeLifecycle) => void;
  onSingleNodeVerb?: (verb: "requeue" | "cancel", node: LoopNodeLifecycle) => void;
}) {
  const singleNode = group.singleNode;
  const count = group.nodes.length;
  const copy = quarantineReasonCopy(group.reason, count, singleNode?.label);
  const partialChanged = group.isWatchReason && group.changedCount > 0 && group.leftCount > 0;
  const allChanged = !group.isWatchReason || group.leftCount === 0;

  const primaryAction = (): { label: string; onClick: () => void; testId: string } | null => {
    if (runEnded) return null;
    if (singleNode) {
      if (group.isWatchReason && group.leftCount > 0) {
        if (!onSingleWatchAmend) return null;
        return {
          label: copy.singleChangeLabel,
          onClick: () => onSingleWatchAmend(singleNode),
          testId: `loop-quarantine-cause-primary-${group.reason}`,
        };
      }
      if (!onSingleNodeVerb) return null;
      return {
        label: "Retry…",
        onClick: () => onSingleNodeVerb("requeue", singleNode),
        testId: `loop-quarantine-cause-primary-${group.reason}`,
      };
    }
    if (!onGroupAction) return null;
    if (group.isWatchReason && group.changedCount === 0) {
      return {
        label: copy.changeAllLabel,
        onClick: () => onGroupAction({ action: "amend", group }),
        testId: `loop-quarantine-cause-primary-${group.reason}`,
      };
    }
    if (partialChanged) {
      return {
        label: `Retry the ${group.changedCount} changed…`,
        onClick: () => onGroupAction({ action: "requeue", group }),
        testId: `loop-quarantine-cause-primary-${group.reason}`,
      };
    }
    return {
      label: "Retry all…",
      onClick: () => onGroupAction({ action: "requeue", group }),
      testId: `loop-quarantine-cause-primary-${group.reason}`,
    };
  };

  const primary = primaryAction();
  const canOpenReview = singleNode ? Boolean(onOpenQuarantine) : Boolean(onOpenQuarantineGroup);
  const openReview = () => {
    if (singleNode) onOpenQuarantine?.(singleNode.nodeId);
    else onOpenQuarantineGroup?.(group.reason);
  };
  const showMenu = !runEnded && (singleNode ? Boolean(onSingleNodeVerb) : Boolean(onGroupAction));

  return (
    <div
      className={`flex items-start gap-3 px-4 py-3.5 ${borderTop ? "border-t border-line-soft" : ""}`}
      data-testid={`loop-quarantine-cause-${group.reason}`}
    >
      <StateGlyph className="mt-1" state="attention" />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-ws-name font-medium text-fg-strong">{copy.title}</span>
          {partialChanged ? (
            <Pill size="xs" tone="warning">
              {`${group.changedCount} of ${count} changed`}
            </Pill>
          ) : group.isWatchReason && allChanged ? (
            <Pill size="xs" tone="info">
              {count === 1 ? "Changed" : "All changed"}
            </Pill>
          ) : null}
        </div>
        <p className="mt-1 max-w-[62ch] text-small-body leading-relaxed text-muted-foreground">
          {runEnded ? `${copy.detail} This run has ended.` : copy.detail}
        </p>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          {primary ? (
            <Button
              data-testid={primary.testId}
              disabled={isPending}
              onClick={primary.onClick}
              size="sm"
              type="button"
              variant="primary"
            >
              {primary.label}
            </Button>
          ) : null}
          {canOpenReview ? (
            <Button
              data-testid={`loop-quarantine-cause-review-${group.reason}`}
              onClick={openReview}
              size="sm"
              type="button"
              variant="secondary"
            >
              {singleNode ? "Review" : "Review steps"}
            </Button>
          ) : null}
          {showMenu ? (
            <QuarantineCauseMenu
              allChanged={allChanged}
              group={group}
              isPending={isPending}
              onGroupAction={onGroupAction}
              onSingleNodeVerb={onSingleNodeVerb}
              onSingleWatchAmend={onSingleWatchAmend}
              partialChanged={partialChanged}
            />
          ) : null}
        </div>
      </div>
    </div>
  );
}

function QuarantineCauseMenu({
  group,
  partialChanged,
  allChanged,
  isPending,
  onGroupAction,
  onSingleWatchAmend,
  onSingleNodeVerb,
}: {
  group: QuarantineCauseGroup;
  partialChanged: boolean;
  allChanged: boolean;
  isPending: boolean;
  onGroupAction?: (request: LoopQuarantineGroupAction) => void;
  onSingleWatchAmend?: (node: LoopNodeLifecycle) => void;
  onSingleNodeVerb?: (verb: "requeue" | "cancel", node: LoopNodeLifecycle) => void;
}) {
  const singleNode = group.singleNode;
  const showChangeInMenu = group.isWatchReason && (partialChanged || allChanged);
  const changeMenuLabel = singleNode
    ? "Change again…"
    : partialChanged
      ? `Change the ${group.leftCount} left…`
      : "Change all…";

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={`More actions for ${group.reason}`}
            data-testid={`loop-quarantine-cause-menu-${group.reason}`}
            disabled={isPending}
            size="sm"
            type="button"
            variant="ghost"
          />
        }
      >
        <MoreHorizontal aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="min-w-48">
        {showChangeInMenu ? (
          <>
            <DropdownMenuItem
              data-testid={`loop-quarantine-cause-menu-change-${group.reason}`}
              onClick={() => {
                if (singleNode) onSingleWatchAmend?.(singleNode);
                else onGroupAction?.({ action: "amend", group });
              }}
            >
              <Pencil aria-hidden="true" className="size-3.5" />
              {changeMenuLabel}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
          </>
        ) : null}
        <DropdownMenuItem
          className="text-destructive focus:text-destructive"
          data-testid={`loop-quarantine-cause-menu-cancel-${group.reason}`}
          onClick={() => {
            if (singleNode) onSingleNodeVerb?.("cancel", singleNode);
            else onGroupAction?.({ action: "cancel", group });
          }}
        >
          <Ban aria-hidden="true" className="size-3.5" />
          {singleNode ? "Cancel…" : "Cancel all…"}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
