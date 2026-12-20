import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { History, Info, Lightbulb, Pencil, ShieldAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Eyebrow,
  formatAbsoluteTime,
  formatRelativeTime,
  MetadataTile,
  ScrollArea,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@compozy/ui";

import type { LoopDefinition, LoopWatchEventsState } from "../../types";
import { LOOP_NODE_VERB_PRESENTATION, type LoopNodeVerb } from "../../lib/loop-node-controls";
import { LOOP_NODE_VERB_ICONS } from "../../lib/loop-node-verb-icons";
import type { LoopNodeLifecycle } from "../../lib/loop-node-lifecycle";
import {
  isWatchQuarantineReason,
  quarantineEntryNeedsWatchAmend,
  type LoopQuarantineEntry,
} from "../../lib/loop-quarantine-entry";
import {
  extractNodeWatchContext,
  plainWaitEventLabel,
  quarantineReasonCopy,
  type NodeWatchContext,
  type QuarantineCauseGroup,
} from "../../lib/loop-quarantine-recovery";
import { LoopSection } from "../loop-section";
import { LoopQuarantineChain } from "./loop-quarantine-chain";
import { LoopQuarantineGroupView } from "./recovery/loop-quarantine-group-view";
import type { LoopQuarantineGroupAction } from "./recovery/loop-quarantine-rows";

interface LoopQuarantineSheetProps {
  /** The quarantined node, or null when showing a grouped cause or closed. */
  node: LoopNodeLifecycle | null;
  /** Optional grouped cause when reviewing many steps that share one quarantine reason. */
  group?: QuarantineCauseGroup | null;
  definition?: LoopDefinition;
  watchEvents?: LoopWatchEventsState | null;
  open: boolean;
  isRequeuePending?: boolean;
  /** The run reached a terminal status, so the daemon rejects requeue and cancel. */
  runEnded?: boolean;
  onOpenChange: (open: boolean) => void;
  onVerb: (verb: LoopNodeVerb, node: LoopNodeLifecycle) => void;
  onAmendWatch?: (node: LoopNodeLifecycle) => void;
  onGroupAction?: (request: LoopQuarantineGroupAction) => void;
  onInspectNode?: (nodeId: string) => void;
  /** Slot for the requeue confirm dialog, nested inside the sheet. */
  children?: ReactNode;
}

interface QuarantineFactTile {
  key: string;
  label: string;
  value: string | number;
  detail?: string;
}

function countGist(attempts: number, episodes: number, locale = getLocale()): string {
  return [
    attempts > 0
      ? `${attempts} ${attempts === 1 ? m.loops_attempt({}, { locale }) : m.loops_attempts({}, { locale })}`
      : null,
    episodes > 0
      ? `${episodes} ${episodes === 1 ? m.loops_episode({}, { locale }) : m.loops_episodes({}, { locale })}`
      : null,
  ]
    .filter(Boolean)
    .join(" · ");
}

function requeueDetail(requeues: number, locale = getLocale()): string {
  if (requeues === 0) return m.loops_first_time({}, { locale });
  return m.loops_after_requeues_value(
    {
      requeues,
      value: requeues === 1 ? m.loops_retry_2({}, { locale }) : m.loops_retries({}, { locale }),
    },
    { locale }
  );
}

function buildWatchFactTile(
  watchContext: NodeWatchContext | null,
  target: string,
  locale = getLocale()
): QuarantineFactTile | null {
  if (watchContext?.amendedKind) {
    return {
      key: "watch",
      label: m.loops_updated_wait({}, { locale }),
      value: plainWaitEventLabel(watchContext.amendedKind, locale),
      detail: watchContext.amendedFilter ?? watchContext.amendedKind,
    };
  }
  if (watchContext?.savedKind) {
    return {
      key: "watch",
      label: m.loops_waiting_for({}, { locale }),
      value: watchContext.savedKind,
      detail: watchContext.savedFilter || undefined,
    };
  }
  if (target) {
    return { key: "target", label: m.loops_target({}, { locale }), value: target };
  }
  return null;
}

function buildQuarantineFactTiles(
  node: LoopNodeLifecycle,
  entry: LoopQuarantineEntry,
  definition: LoopDefinition | undefined,
  watchEvents: LoopWatchEventsState | null | undefined,
  locale = getLocale()
): QuarantineFactTile[] {
  const isWatch = isWatchQuarantineReason(entry.reason);
  const watchContext = isWatch ? extractNodeWatchContext(definition, node, watchEvents) : null;
  const waitingSince = node.quarantinedAt ?? entry.quarantinedAt;
  const tiles: QuarantineFactTile[] = [];

  if (!entry.reason || entry.attemptCount > 0) {
    tiles.push({
      key: "tries",
      label: m.loops_tries_2({}, { locale }),
      value: entry.attemptCount,
      detail: m.loops_across_count_count2(
        {
          count: entry.episodes.length,
          count2:
            entry.episodes.length === 1
              ? m.loops_time_2({}, { locale })
              : m.loops_times({}, { locale }),
        },
        { locale }
      ),
    });
  }
  if (!entry.reason || entry.episodes.length > 0) {
    tiles.push({
      key: "held",
      label: m.loops_times_held({}, { locale }),
      value: entry.episodes.length,
      detail: requeueDetail(entry.requeues.length, locale),
    });
  }
  const watchTile = buildWatchFactTile(watchContext, entry.target, locale);
  if (watchTile) tiles.push(watchTile);
  if (waitingSince) {
    tiles.push({
      key: "waiting",
      label: m.loops_waiting_since({}, { locale }),
      value: formatRelativeTime(waitingSince, undefined, locale),
      detail: formatAbsoluteTime(waitingSince, locale),
    });
  }
  return tiles;
}

function QuarantineSingleNodeView({
  node,
  entry,
  definition,
  watchEvents,
  isRequeuePending,
  runEnded,
  onAmendWatch,
  onVerb,
  children,
}: {
  node: LoopNodeLifecycle;
  entry: LoopQuarantineEntry;
  definition?: LoopDefinition;
  watchEvents?: LoopWatchEventsState | null;
  isRequeuePending?: boolean;
  runEnded: boolean;
  onAmendWatch?: (node: LoopNodeLifecycle) => void;
  onVerb: (verb: LoopNodeVerb, node: LoopNodeLifecycle) => void;
  children?: ReactNode;
}) {
  const locale = useLocale();

  const showChain = entry.episodes.length > 0 || !entry.reason;

  return (
    <>
      <QuarantineSheetHeader entry={entry} node={node} />
      <ScrollArea className="min-h-0 flex-1">
        <div className="flex flex-col gap-5 px-5 py-4">
          {entry.reason ? (
            <Alert data-testid="loop-quarantine-upgrade-reason" variant="warning">
              <ShieldAlert aria-hidden="true" />
              <AlertTitle>{m.loops_what_happened({}, { locale })}</AlertTitle>
              <AlertDescription>
                {quarantineReasonCopy(entry.reason, 1, node.label, locale).whatHappened}
              </AlertDescription>
            </Alert>
          ) : null}
          {entry.hint ? (
            <Alert data-testid="loop-quarantine-hint" variant="neutral">
              <Lightbulb aria-hidden="true" />
              <AlertTitle>{m.loops_what_to_try({}, { locale })}</AlertTitle>
              <AlertDescription>{entry.hint}</AlertDescription>
            </Alert>
          ) : null}
          <QuarantineFacts
            definition={definition}
            entry={entry}
            node={node}
            watchEvents={watchEvents}
          />
          {showChain ? <QuarantineChainSection entry={entry} /> : null}
        </div>
      </ScrollArea>
      <QuarantineSheetFooter
        entry={entry}
        isRequeuePending={isRequeuePending}
        node={node}
        onAmendWatch={onAmendWatch}
        onVerb={onVerb}
        runEnded={runEnded}
      />
      {children}
    </>
  );
}

/**
 * The quarantine decision sheet (US-024 AC-1, S8). Renders either a single quarantined
 * step (upgrade reason, watch context, remediation hint, facts, classified failure chain)
 * or a grouped cause list with per-step and bulk actions.
 */
export function LoopQuarantineSheet({
  node,
  group = null,
  definition,
  watchEvents,
  open,
  isRequeuePending,
  runEnded = false,
  onOpenChange,
  onVerb,
  onAmendWatch,
  onGroupAction,
  onInspectNode,
  children,
}: LoopQuarantineSheetProps) {
  const entry = node?.quarantineEntry ?? null;
  const showGroup = !node && group !== null;

  return (
    <Sheet onOpenChange={onOpenChange} open={open}>
      <SheetContent
        className="flex w-full flex-col gap-0 p-0 sm:max-w-(--width-modal-sm)"
        data-testid="loop-quarantine-sheet"
      >
        {showGroup ? (
          <>
            <LoopQuarantineGroupView
              group={group}
              isPending={isRequeuePending}
              onAmendWatch={onAmendWatch}
              onGroupAction={onGroupAction}
              onInspectNode={onInspectNode}
              onVerb={onVerb}
              runEnded={runEnded}
            />
            {children}
          </>
        ) : node && entry ? (
          <QuarantineSingleNodeView
            definition={definition}
            entry={entry}
            isRequeuePending={isRequeuePending}
            node={node}
            onAmendWatch={onAmendWatch}
            onVerb={onVerb}
            runEnded={runEnded}
            watchEvents={watchEvents}
          >
            {children}
          </QuarantineSingleNodeView>
        ) : (
          <QuarantineSheetEmpty node={node} />
        )}
      </SheetContent>
    </Sheet>
  );
}

function QuarantineSheetHeader({
  node,
  entry,
}: {
  node: LoopNodeLifecycle;
  entry: LoopQuarantineEntry;
}) {
  const locale = useLocale();

  const description = entry.reason
    ? quarantineReasonCopy(entry.reason, 1, node.label, locale).title
    : m.loops_needs_a_decision_after_attemptcount_value_in_round(
        {
          attemptCount: entry.attemptCount,
          value:
            entry.attemptCount === 1 ? m.loops_try({}, { locale }) : m.loops_tries({}, { locale }),
          generation: node.generation,
        },
        { locale }
      );
  return (
    <SheetHeader className="gap-2 border-b border-line px-5 py-4">
      <div className="flex items-start gap-3">
        <span
          aria-hidden="true"
          className="mt-0.5 inline-flex size-9 shrink-0 items-center justify-center rounded-md bg-warning-tint text-warning ring-1 ring-warning/24 ring-inset"
        >
          <ShieldAlert className="size-4" />
        </span>
        <div className="min-w-0">
          <Eyebrow className="text-warning">{m.loops_needs_a_decision_2({}, { locale })}</Eyebrow>
          <SheetTitle className="mt-0.5 wrap-anywhere" title={node.nodeId}>
            {node.label}
          </SheetTitle>
          <SheetDescription className="mt-1">{description}</SheetDescription>
        </div>
      </div>
    </SheetHeader>
  );
}

function QuarantineFacts({
  node,
  entry,
  definition,
  watchEvents,
}: {
  node: LoopNodeLifecycle;
  entry: LoopQuarantineEntry;
  definition?: LoopDefinition;
  watchEvents?: LoopWatchEventsState | null;
}) {
  const locale = useLocale();

  const tiles = buildQuarantineFactTiles(node, entry, definition, watchEvents, locale);

  return (
    <LoopSection
      data-testid="loop-quarantine-facts"
      icon={<Info />}
      title={m.loops_at_a_glance({}, { locale })}
    >
      <div className="grid grid-cols-2 gap-2">
        {tiles.map(tile => (
          <MetadataTile detail={tile.detail} key={tile.key} label={tile.label} value={tile.value} />
        ))}
      </div>
      {entry.inputRef ? (
        <div className="mt-2 rounded-md bg-sunken px-3 py-2.5">
          <Eyebrow className="text-muted-foreground">{m.loops_input({}, { locale })}</Eyebrow>
          <p className="mt-1 wrap-anywhere select-text font-mono text-mono-id text-fg">
            {entry.inputRef}
          </p>
        </div>
      ) : null}
    </LoopSection>
  );
}

function QuarantineChainSection({ entry }: { entry: LoopQuarantineEntry }) {
  const locale = useLocale();

  return (
    <LoopSection
      data-testid="loop-quarantine-chain"
      gist={countGist(entry.attemptCount, entry.episodes.length, locale) || undefined}
      icon={<History />}
      title={m.loops_what_failed_in_order({}, { locale })}
    >
      <LoopQuarantineChain entry={entry} />
      {entry.truncated ? (
        <p className="mt-2 text-form-hint text-subtle">
          {m.loops_older_failures_were_dropped_to_keep_this_record({}, { locale })}
        </p>
      ) : null}
    </LoopSection>
  );
}

function QuarantineSheetFooter({
  node,
  entry,
  runEnded,
  isRequeuePending,
  onVerb,
  onAmendWatch,
}: {
  node: LoopNodeLifecycle;
  entry: LoopQuarantineEntry;
  runEnded: boolean;
  isRequeuePending?: boolean;
  onVerb: (verb: LoopNodeVerb, node: LoopNodeLifecycle) => void;
  onAmendWatch?: (node: LoopNodeLifecycle) => void;
}) {
  const locale = useLocale();

  const CancelIcon = LOOP_NODE_VERB_ICONS.cancel;
  const needsAmend = quarantineEntryNeedsWatchAmend(entry);
  const copy = entry.reason ? quarantineReasonCopy(entry.reason, 1, node.label, locale) : null;

  return (
    <SheetFooter className="flex-row flex-wrap items-center justify-between gap-3 border-t border-line px-5 py-3">
      <span className="text-small-body text-muted-foreground" data-testid="loop-quarantine-foot">
        {runEnded
          ? m.loops_this_run_has_ended_the_entry_is_kept({}, { locale })
          : needsAmend
            ? m.loops_update_what_this_step_waits_for_before_retrying({}, { locale })
            : m.loops_the_run_keeps_working_holding_a_step_for({}, { locale })}
      </span>
      <span className="ms-auto flex flex-wrap items-center justify-end gap-2">
        {node.quarantined && !runEnded ? (
          <>
            <Button
              data-testid="loop-quarantine-cancel"
              onClick={() => onVerb("cancel", node)}
              type="button"
              variant="secondary"
            >
              <CancelIcon className="size-3.5" />
              {LOOP_NODE_VERB_PRESENTATION(locale).cancel.label}
            </Button>
            {needsAmend && onAmendWatch ? (
              <Button
                data-testid="loop-quarantine-amend"
                disabled={isRequeuePending}
                onClick={() => onAmendWatch(node)}
                type="button"
                variant="primary"
              >
                <Pencil aria-hidden="true" className="size-3.5" />
                {copy?.singleChangeLabel ?? m.loops_change({}, { locale })}
              </Button>
            ) : !needsAmend ? (
              <Button
                data-testid="loop-quarantine-requeue"
                disabled={isRequeuePending}
                onClick={() => onVerb("requeue", node)}
                type="button"
                variant="primary"
              >
                {m.loops_retry({}, { locale })}
              </Button>
            ) : null}
          </>
        ) : null}
      </span>
    </SheetFooter>
  );
}

function QuarantineSheetEmpty({ node }: { node: LoopNodeLifecycle | null }) {
  const locale = useLocale();

  return (
    <div className="px-5 py-6">
      <SheetTitle>{m.loops_nothing_needs_a_decision({}, { locale })}</SheetTitle>
      <SheetDescription className="mt-1">
        {node
          ? m.loops_label_does_not_need_a_decision_so_there({ label: node.label }, { locale }) +
            m.loops_if_a_step_is_waiting_on_one_that({}, { locale })
          : m.loops_this_step_has_nothing_to_show_pick_a({}, { locale })}
      </SheetDescription>
    </div>
  );
}
