import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Clock3, Play, RotateCcw } from "@compozy/ui/icons";
import { useState } from "react";
import { Button, Pill, PillLink, useRelativeTick } from "@compozy/ui";
import { formatRelativeClock, formatSnoozedUntilLabel } from "@/systems/agent/companion-view";
import { useVisibleProposal } from "../../../hooks/use-visible-proposal";
import { ProposalSnoozeMenu } from "../proposal-snooze-menu";
import type { CompanionProposalItem } from "./always-on-companion-types";

export interface CompanionProposalHandlers {
  onPick: (item: CompanionProposalItem) => void;
  onSnooze: (item: CompanionProposalItem, untilIso: string) => void;
  onUnsnooze: (item: CompanionProposalItem) => void;
  onDismiss: (item: CompanionProposalItem) => void;
  busyProposalId?: string | null;
  errorMessage?: string | null;
}

export function CompactProposalRow({
  item,
  handlers,
  grouped,
  onSeen,
  readOnly,
  now,
}: {
  item: CompanionProposalItem;
  handlers: CompanionProposalHandlers;
  grouped?: boolean;
  onSeen?: (item: CompanionProposalItem) => void;
  readOnly: boolean;
  now?: Date;
}) {
  const locale = useLocale();

  const visible = useVisibleProposal(
    item.id,
    !readOnly && item.state === "pending" && item.picksTracked && onSeen
      ? () => onSeen(item)
      : undefined
  );
  const [expanded, setExpanded] = useState(false);
  const tick = useRelativeTick(item.createdAt);
  const at = now ?? new Date(tick);

  if (item.state === "snoozed") {
    return <SnoozedProposalRow at={at} handlers={handlers} item={item} readOnly={readOnly} />;
  }

  return (
    <div
      className={
        grouped
          ? "flex flex-col gap-2 p-3"
          : "flex flex-col gap-2 rounded-md bg-card p-3 shadow-card"
      }
      ref={visible}
      data-testid={`companion-proposal-${item.id}`}
    >
      <ProposalDetails
        at={at}
        expanded={expanded}
        item={item}
        onToggle={() => setExpanded(!expanded)}
      />

      {item.picksTracked ? (
        readOnly ? null : (
          <ProposalActions handlers={handlers} item={item} now={now} />
        )
      ) : (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-soft pt-2 text-eyebrow text-subtle">
          <span>
            {m.session_background_older_format_reply_in_conversation_to_run({}, { locale })}
          </span>
          <Pill size="xs" tone="neutral">
            {m.session_background_untracked({}, { locale })}
          </Pill>
        </div>
      )}
    </div>
  );
}

function ProposalDetails({
  item,
  at,
  expanded,
  onToggle,
}: {
  item: CompanionProposalItem;
  at: Date;
  expanded: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <div className="flex items-center gap-1.5 text-eyebrow text-subtle">
        <span className="tabular-nums">
          {formatRelativeClock(item.createdAt, at.getTime(), locale) ||
            m.session_background_recent({}, { locale })}
        </span>
        {item.body ? (
          <button
            aria-expanded={expanded}
            className="ml-auto cursor-pointer text-eyebrow text-subtle hover:text-fg"
            onClick={onToggle}
            type="button"
          >
            {expanded
              ? m.session_background_hide({}, { locale })
              : m.session_background_details({}, { locale })}
          </button>
        ) : null}
      </div>
      <h4 className="truncate text-small-body font-medium text-fg-strong">{item.title}</h4>
      {item.fact ? <p className="text-small-body text-muted-foreground">{item.fact}</p> : null}
      <ProposalSource item={item} />
      {expanded && item.body ? (
        <p className="text-small-body text-muted-foreground">{item.body}</p>
      ) : null}
      {item.autoAcceptNote ? (
        <span className="text-eyebrow text-warning">{item.autoAcceptNote}</span>
      ) : null}
    </div>
  );
}

function ProposalSource({ item }: { item: CompanionProposalItem }) {
  const locale = useLocale();
  if (!item.sourceURL) {
    return item.source ? (
      <span className="truncate text-eyebrow text-subtle">{item.source}</span>
    ) : null;
  }
  const label = item.source || m.session_background_open({}, { locale });
  return (
    <PillLink
      className="max-w-full self-start"
      render={<a aria-label={label} href={item.sourceURL} rel="noreferrer" target="_blank" />}
      tone="neutral"
    >
      <span className="truncate">{label}</span>
    </PillLink>
  );
}

function SnoozedProposalRow({
  item,
  handlers,
  readOnly,
  at,
}: {
  item: CompanionProposalItem;
  handlers: CompanionProposalHandlers;
  readOnly: boolean;
  at: Date;
}) {
  const locale = useLocale();
  const untilLabel = formatSnoozedUntilLabel(item.snoozedUntil, at, locale);
  return (
    <div
      className="flex flex-wrap items-center justify-between gap-2 rounded-md bg-sunken px-3 py-2"
      data-testid={`companion-snoozed-${item.id}`}
    >
      <div className="flex min-w-0 items-center gap-1.5 text-small-body text-muted-foreground">
        <Clock3 aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <span className="min-w-0 truncate">
          <span className="font-medium text-fg">{item.title}</span>
          {untilLabel
            ? m.session_background_until_until_label({ until_label: untilLabel }, { locale })
            : ""}
        </span>
      </div>
      {!readOnly ? (
        <Button
          aria-label={m.session_background_unsnooze_title({ title: item.title }, { locale })}
          disabled={handlers.busyProposalId === item.id}
          onClick={() => handlers.onUnsnooze(item)}
          size="xs"
          type="button"
          variant="secondary"
        >
          <RotateCcw aria-hidden="true" className="size-3" />
          {m.session_background_unsnooze({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function ProposalActions({
  item,
  handlers,
  now,
}: {
  item: CompanionProposalItem;
  handlers: CompanionProposalHandlers;
  now?: Date;
}) {
  const locale = useLocale();
  const busy = handlers.busyProposalId === item.id;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <Button
        aria-label={
          item.actionText || m.session_background_pick_title({ title: item.title }, { locale })
        }
        disabled={busy}
        onClick={() => handlers.onPick(item)}
        size="xs"
        type="button"
      >
        <Play aria-hidden="true" className="size-3" />
        {item.actionText || m.session_background_pick({}, { locale })}
      </Button>
      <ProposalSnoozeMenu
        disabled={busy}
        now={now}
        onSnooze={until => handlers.onSnooze(item, until)}
        proposalTitle={item.title}
        size="xs"
      />
      <Button
        aria-label={m.session_background_dismiss_title({ title: item.title }, { locale })}
        disabled={busy}
        onClick={() => handlers.onDismiss(item)}
        size="xs"
        type="button"
        variant="ghost"
      >
        {m.session_background_dismiss({}, { locale })}
      </Button>
    </div>
  );
}

export function PendingProposals({
  items,
  handlers,
  onSeen,
  readOnly,
  now,
}: {
  items: readonly CompanionProposalItem[];
  handlers: CompanionProposalHandlers;
  onSeen?: (item: CompanionProposalItem) => void;
  readOnly: boolean;
  now?: Date;
}) {
  const locale = useLocale();
  const [all, setAll] = useState(false);
  const groups = new Map<string, CompanionProposalItem[]>();
  for (const item of items) {
    const key = item.groupKey ? "group:" + item.groupKey : item.id;
    const group = groups.get(key);
    if (group) group.push(item);
    else groups.set(key, [item]);
  }
  return (
    <>
      {Array.from(groups)
        .slice(0, all ? groups.size : 3)
        .map(([key, group]) => (
          <div
            key={key}
            data-testid={group[0]?.groupKey ? "companion-released-group" : undefined}
            className={
              group[0]?.groupKey
                ? "divide-y divide-line-soft rounded-md bg-card shadow-card"
                : undefined
            }
          >
            {group.map(item => (
              <CompactProposalRow
                key={item.id}
                item={item}
                grouped={!!item.groupKey}
                handlers={handlers}
                onSeen={onSeen}
                readOnly={readOnly}
                now={now}
              />
            ))}
          </div>
        ))}
      {groups.size > 3 && !all ? (
        <Button
          className="self-start"
          variant="link"
          size="xs"
          type="button"
          onClick={() => setAll(true)}
        >
          {m.session_background_needs_all({}, { locale })}
        </Button>
      ) : null}
    </>
  );
}
