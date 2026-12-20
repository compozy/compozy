import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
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
  type QuarantineReasonCopy,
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

interface CausePrimaryAction {
  label: string;
  onClick: () => void;
  testId: string;
}

function nodeRowKey(node: LoopNodeLifecycle): string {
  return `${node.nodeId}${node.itemIndex === null ? "" : `-${node.itemIndex}`}-g${node.generation}`;
}

function genericDetail(attempts: number, runEnded: boolean, locale = getLocale()): string {
  const lead =
    attempts === 1
      ? m.loops_one_try_needed({}, { locale })
      : attempts > 0
        ? m.loops_needs_a_decision_after_attempts_tries({ attempts }, { locale })
        : m.loops_needs_a_decision_3({}, { locale });
  return runEnded
    ? m.loops_lead_this_run_has_ended({ lead }, { locale })
    : m.loops_lead_retry_it_once_the_problem_is_fixed({ lead }, { locale });
}

function resolveCausePrimaryAction(
  params: {
    group: QuarantineCauseGroup;
    copy: QuarantineReasonCopy;
    partialChanged: boolean;
    runEnded: boolean;
    onGroupAction?: (request: LoopQuarantineGroupAction) => void;
    onSingleWatchAmend?: (node: LoopNodeLifecycle) => void;
    onSingleNodeVerb?: (verb: "requeue" | "cancel", node: LoopNodeLifecycle) => void;
  },
  locale = getLocale()
): CausePrimaryAction | null {
  const {
    group,
    copy,
    partialChanged,
    runEnded,
    onGroupAction,
    onSingleWatchAmend,
    onSingleNodeVerb,
  } = params;
  if (runEnded) return null;
  const testId = `loop-quarantine-cause-primary-${group.reason}`;
  const { singleNode } = group;
  if (singleNode) {
    if (group.isWatchReason && group.leftCount > 0) {
      if (!onSingleWatchAmend) return null;
      return {
        label: copy.singleChangeLabel,
        onClick: () => onSingleWatchAmend(singleNode),
        testId,
      };
    }
    if (!onSingleNodeVerb) return null;
    return {
      label: m.loops_retry({}, { locale }),
      onClick: () => onSingleNodeVerb("requeue", singleNode),
      testId,
    };
  }
  if (!onGroupAction) return null;
  if (group.isWatchReason && group.changedCount === 0) {
    return {
      label: copy.changeAllLabel,
      onClick: () => onGroupAction({ action: "amend", group }),
      testId,
    };
  }
  const label = partialChanged
    ? m.loops_retry_the_changedcount_changed({ changedCount: group.changedCount }, { locale })
    : m.loops_retry_all({}, { locale });
  return { label, onClick: () => onGroupAction({ action: "requeue", group }), testId };
}

function resolveCauseStatusBadge(
  group: QuarantineCauseGroup,
  partialChanged: boolean,
  allChanged: boolean,
  locale = getLocale()
): { label: string; tone: "warning" | "info" } | null {
  const count = group.nodes.length;
  if (partialChanged) {
    return {
      label: m.loops_changedcount_of_count_changed(
        { changedCount: group.changedCount, count },
        { locale }
      ),
      tone: "warning",
    };
  }
  if (group.isWatchReason && allChanged) {
    return {
      label: count === 1 ? m.loops_changed({}, { locale }) : m.loops_all_changed({}, { locale }),
      tone: "info",
    };
  }
  return null;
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
  const locale = useLocale();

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
                {node.label} {m.loops_needs_a_decision({}, { locale })}
              </div>
              <p
                className="mt-1 max-w-[62ch] text-small-body leading-relaxed text-muted-foreground"
                data-testid={`loop-run-needs-quarantine-detail-${rowKey}`}
              >
                {genericDetail(attempts, runEnded, locale)}
              </p>
            </div>
            <span className="flex shrink-0 items-center gap-2 pt-0.5">
              {node.quarantinedAt ? (
                <span className="font-mono text-mono-id whitespace-nowrap text-subtle">
                  {formatRelativeTime(node.quarantinedAt, undefined, locale)}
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
                  {m.loops_view_details({}, { locale })}
                </Button>
              ) : null}
            </span>
          </div>
        );
      })}
    </>
  );
}

interface QuarantineCauseRowProps {
  group: QuarantineCauseGroup;
  borderTop: boolean;
  runEnded: boolean;
  isPending: boolean;
  onOpenQuarantine?: (nodeId: string) => void;
  onOpenQuarantineGroup?: (reason: string) => void;
  onGroupAction?: (request: LoopQuarantineGroupAction) => void;
  onSingleWatchAmend?: (node: LoopNodeLifecycle) => void;
  onSingleNodeVerb?: (verb: "requeue" | "cancel", node: LoopNodeLifecycle) => void;
}

function resolveCauseRowModel(props: QuarantineCauseRowProps, locale = getLocale()) {
  const {
    group,
    runEnded,
    onOpenQuarantine,
    onOpenQuarantineGroup,
    onGroupAction,
    onSingleWatchAmend,
    onSingleNodeVerb,
  } = props;
  const { singleNode } = group;
  const copy = quarantineReasonCopy(group.reason, group.nodes.length, singleNode?.label, locale);
  const partialChanged = group.isWatchReason && group.changedCount > 0 && group.leftCount > 0;
  const allChanged = !group.isWatchReason || group.leftCount === 0;
  const primary = resolveCausePrimaryAction(
    {
      group,
      copy,
      partialChanged,
      runEnded,
      onGroupAction,
      onSingleWatchAmend,
      onSingleNodeVerb,
    },
    locale
  );
  const badge = resolveCauseStatusBadge(group, partialChanged, allChanged, locale);
  const reviewAction = singleNode
    ? onOpenQuarantine
      ? {
          label: m.loops_review({}, { locale }),
          onClick: () => onOpenQuarantine(singleNode.nodeId),
        }
      : null
    : onOpenQuarantineGroup
      ? {
          label: m.loops_review_steps({}, { locale }),
          onClick: () => onOpenQuarantineGroup(group.reason),
        }
      : null;
  const showMenu = !runEnded && (singleNode ? Boolean(onSingleNodeVerb) : Boolean(onGroupAction));
  const detailText = runEnded
    ? m.loops_detail_this_run_has_ended({ detail: copy.detail }, { locale })
    : copy.detail;
  return { copy, partialChanged, allChanged, primary, badge, reviewAction, showMenu, detailText };
}

function QuarantineCauseRow(props: QuarantineCauseRowProps) {
  const locale = useLocale();

  const { group, borderTop, isPending, onGroupAction, onSingleWatchAmend, onSingleNodeVerb } =
    props;
  const model = resolveCauseRowModel(props, locale);

  return (
    <div
      className={`flex items-start gap-3 px-4 py-3.5 ${borderTop ? "border-t border-line-soft" : ""}`}
      data-testid={`loop-quarantine-cause-${group.reason}`}
    >
      <StateGlyph className="mt-1" state="attention" />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-ws-name font-medium text-fg-strong">{model.copy.title}</span>
          {model.badge ? (
            <Pill size="xs" tone={model.badge.tone}>
              {model.badge.label}
            </Pill>
          ) : null}
        </div>
        <p className="mt-1 max-w-[62ch] text-small-body leading-relaxed text-muted-foreground">
          {model.detailText}
        </p>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          {model.primary ? (
            <Button
              data-testid={model.primary.testId}
              disabled={isPending}
              onClick={model.primary.onClick}
              size="sm"
              type="button"
              variant="primary"
            >
              {model.primary.label}
            </Button>
          ) : null}
          {model.reviewAction ? (
            <Button
              data-testid={`loop-quarantine-cause-review-${group.reason}`}
              onClick={model.reviewAction.onClick}
              size="sm"
              type="button"
              variant="secondary"
            >
              {model.reviewAction.label}
            </Button>
          ) : null}
          {model.showMenu ? (
            <QuarantineCauseMenu
              allChanged={model.allChanged}
              group={group}
              isPending={isPending}
              onGroupAction={onGroupAction}
              onSingleNodeVerb={onSingleNodeVerb}
              onSingleWatchAmend={onSingleWatchAmend}
              partialChanged={model.partialChanged}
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
  const locale = useLocale();

  const singleNode = group.singleNode;
  const showChangeInMenu = group.isWatchReason && (partialChanged || allChanged);
  const changeMenuLabel = singleNode
    ? m.loops_change_again({}, { locale })
    : partialChanged
      ? m.loops_change_the_leftcount_left({ leftCount: group.leftCount }, { locale })
      : m.loops_change_all({}, { locale });

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={m.loops_more_actions_for_reason({ reason: group.reason }, { locale })}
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
          {singleNode ? m.loops_cancel({}, { locale }) : m.loops_cancel_all({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
