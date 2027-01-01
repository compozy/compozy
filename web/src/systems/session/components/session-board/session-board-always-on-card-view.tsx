import type { SessionInstanceSummaryPayload } from "@compozy/client-core/always-on";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { Eye } from "@compozy/ui/icons";

import { formatAbsoluteTime, Pill, Time } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { isSingular } from "@/lib/plural";
import { cn } from "@/lib/utils";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import type { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { ComputerMetaLabel } from "@/systems/computers/components/computer-chip";

import {
  alwaysOnBoardStatusPill,
  type AlwaysOnBoardStatusView,
  alwaysOnRowSummary,
  type AlwaysOnRowSummaryView,
} from "../../lib/always-on-session-view";
import { sessionBoardCardRollup } from "../../lib/session-board-card";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import type { SessionRowComputerInfo } from "../../lib/session-list-computer";
import { SessionBoardCardRollupMark } from "./session-board-card-rollup-mark";
import type { SessionBoardCardViewProps } from "./session-board-card-view";
import { sessionBoardCardSurfaceClassName } from "./session-board-card-surface";
import { SESSION_BOARD_CARD_FOOTER_ROW, SESSION_BOARD_CARD_META_ROW } from "./sessions-board-frame";

export interface SessionBoardAlwaysOnCardViewProps extends SessionBoardCardViewProps {
  summary: SessionInstanceSummaryPayload;
  effectiveComputerId: ComputerId;
  computer?: SessionRowComputerInfo;
  agent: ReturnType<typeof useAgentIdentityView>;
  labelsSlot?: ReactNode;
}

function buildAlwaysOnCardAriaLabel(
  {
    title,
    placeLabel,
    linkedMore,
    status,
    summaryView,
    watchText,
    updatedAt,
  }: {
    title: string;
    placeLabel: string | null;
    linkedMore: string | undefined;
    status: AlwaysOnBoardStatusView;
    summaryView: AlwaysOnRowSummaryView;
    watchText: string;
    updatedAt: string;
  },
  locale: Locale
): string {
  return [
    title,
    placeLabel,
    linkedMore,
    status.label,
    summaryView.line2Text,
    watchText,
    summaryView.attentionCount > 0 ? attentionLabel(summaryView.attentionCount, locale) : null,
    // The label does not tick: an absolute time stays true while the visible `Time` advances.
    formatAbsoluteTime(updatedAt, locale),
  ]
    .filter(Boolean)
    .join(", ");
}

function attentionLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_board_attention_one({ count }, { locale })
    : m.session_board_attention_many({ count }, { locale });
}

function AlwaysOnCardMetaRow({
  sessionId,
  placeLabel,
  computer,
  metaExtra,
  status,
}: {
  sessionId: string;
  placeLabel: string | null;
  computer?: SessionRowComputerInfo;
  metaExtra?: ReactNode;
  status: AlwaysOnBoardStatusView;
}) {
  return (
    <span className={cn(SESSION_BOARD_CARD_META_ROW, "pointer-events-none relative z-10")}>
      <span
        className="flex min-w-0 flex-1 items-center gap-1.25 font-sans text-eyebrow tracking-eyebrow whitespace-nowrap text-muted-foreground"
        data-testid={`session-board-card-meta-${sessionId}`}
      >
        {placeLabel ? (
          <span className="min-w-0 truncate" title={placeLabel}>
            {placeLabel}
          </span>
        ) : null}
        {computer ? (
          <ComputerMetaLabel
            iconKind={computer.iconKind}
            name={computer.name}
            offline={computer.offline}
            platform={computer.platform}
          />
        ) : null}
        {metaExtra}
      </span>
      <Pill
        className="ml-auto shrink-0"
        data-testid={`session-board-card-status-${sessionId}`}
        form="plain"
        size="xs"
        tone={status.tone}
      >
        <Pill.Dot />
        {status.label}
      </Pill>
    </span>
  );
}

function AlwaysOnCardFooterRow({
  sessionId,
  updatedAt,
  selection,
  watchText,
  rollup,
  attentionCount,
}: {
  sessionId: string;
  updatedAt: string;
  selection: SessionBoardCardViewProps["selection"];
  watchText: string;
  rollup: ReturnType<typeof sessionBoardCardRollup>;
  attentionCount: number;
}) {
  const locale = useLocale();

  const watchIcon = <Eye aria-hidden="true" className="size-3 shrink-0 text-subtle" />;
  return (
    <span className={cn(SESSION_BOARD_CARD_FOOTER_ROW, "pointer-events-none relative z-10")}>
      <span className="flex min-w-0 items-center gap-1 text-muted-foreground">
        {selection ? (
          <span
            className={cn(
              "grid size-4 shrink-0 place-items-center transition-opacity duration-fast group-focus-within/session-card:opacity-0 group-hover/session-card:opacity-0 motion-reduce:transition-none",
              selection.mode && "opacity-0"
            )}
            data-testid={`session-board-card-mark-slot-${sessionId}`}
          >
            {watchIcon}
          </span>
        ) : (
          watchIcon
        )}
        <span
          className="truncate tabular-nums"
          data-testid={`session-board-card-watches-${sessionId}`}
        >
          {watchText}
        </span>
      </span>
      {rollup ? <SessionBoardCardRollupMark rollup={rollup} sessionId={sessionId} /> : null}
      {attentionCount > 0 ? (
        <Pill data-testid={`session-board-card-attention-${sessionId}`} size="xs" tone="attn">
          {attentionLabel(attentionCount, locale)}
        </Pill>
      ) : null}
      <Time
        className="ml-auto shrink-0 font-mono text-mono-id tracking-mono-id text-faint tabular-nums"
        iso={updatedAt}
        mode="compact"
      />
    </span>
  );
}

/**
 * Always-on Kanban board card (`_uiux.md` §3.2 S2):
 * - Stretched underlay `<button>` with sibling `z-20` `<SessionLabelMarks>` (zero nested buttons).
 * - Meta row: scope label (`User` or project) + computer provenance + concise status pill.
 * - Title row: 24px `AgentMark` (with live status dot & provider badge) + agent display name.
 * - Body line: concise 1-line status summary.
 * - Footer row: active watch count + pending attention badge + compact relative `Time`.
 */
export function SessionBoardAlwaysOnCardView({
  session,
  summary,
  effectiveComputerId,
  computer,
  agent,
  workspaceName = null,
  current = false,
  archived = false,
  runtime,
  onOpen,
  selection,
  onActivate,
  embedded = false,
  hideRollup = false,
  metaExtra,
  linkedMore,
  labelsSlot,
  ...intentHandlers
}: SessionBoardAlwaysOnCardViewProps) {
  const locale = useLocale();

  const selected = selection?.selected === true;
  const offline = computer?.offline === true;
  const title = getSessionDisplayTitle(session, () => (agent.known ? agent.label : null), locale);
  const summaryView = alwaysOnRowSummary(session, summary, undefined, locale);
  const status = alwaysOnBoardStatusPill(session, summary, locale);
  const watchCount = summary.active_schedules_count;
  const watchText = `${watchCount} ${watchCount === 1 ? m.session_board_watch({}, { locale }) : m.session_board_watches({}, { locale })}`;
  const rollup = hideRollup ? null : sessionBoardCardRollup(session, locale);
  const ariaLabel = buildAlwaysOnCardAriaLabel(
    {
      title,
      placeLabel: workspaceName,
      linkedMore,
      status,
      summaryView,
      watchText,
      updatedAt: session.updated_at,
    },
    locale
  );

  return (
    <div
      className={sessionBoardCardSurfaceClassName({
        embedded,
        current,
        archived,
        selected,
        offline,
        underlay: true,
      })}
      data-always-on-card={session.agent_name}
      data-archived={archived ? "true" : undefined}
      data-board-column={session.board_column}
      data-selected={selected ? "true" : undefined}
    >
      <button
        aria-current={current ? "true" : undefined}
        aria-label={ariaLabel}
        aria-pressed={selection?.mode ? selected : undefined}
        className="absolute inset-0 z-0 cursor-pointer rounded-[inherit] outline-none"
        data-agent-name={session.agent_name}
        data-archived={archived ? "true" : undefined}
        data-board-column={session.board_column}
        data-computer-id={isRemoteComputerId(effectiveComputerId) ? effectiveComputerId : undefined}
        data-computer-offline={offline ? "true" : undefined}
        data-selected={selected ? "true" : undefined}
        data-session-id={session.id}
        data-testid={`session-board-card-${session.id}`}
        data-workspace-id={session.workspace_id ?? ""}
        onClick={event => (onActivate ? onActivate(event) : onOpen(session))}
        {...intentHandlers}
        title={title}
        type="button"
      />

      <AlwaysOnCardMetaRow
        computer={computer}
        metaExtra={metaExtra}
        placeLabel={workspaceName}
        sessionId={session.id}
        status={status}
      />

      <span className="pointer-events-none relative z-10 flex min-w-0 items-center gap-2">
        <AgentMark
          aria-hidden="true"
          appearance={agent.appearance}
          data-testid={`session-agent-mark-${session.id}`}
          label={title}
          provider={runtime.provider}
          quietIdle
          size={24}
          state={summaryView.avatarState}
          surfaceClassName="ring-card"
        />
        <span
          className={cn(
            "min-w-0 flex-1 truncate text-small-body font-medium text-fg-strong",
            archived && "text-muted-foreground"
          )}
          data-testid={`session-board-card-title-${session.id}`}
        >
          {title}
        </span>
      </span>

      <span
        className="pointer-events-none relative z-10 line-clamp-1 text-eyebrow text-muted-foreground"
        data-testid={`session-board-card-summary-${session.id}`}
      >
        {summaryView.line2Text}
      </span>

      {labelsSlot ? (
        <div
          className="relative z-20 pt-0.5"
          data-testid={`session-board-card-labels-${session.id}`}
        >
          {labelsSlot}
        </div>
      ) : null}

      <AlwaysOnCardFooterRow
        attentionCount={summaryView.attentionCount}
        rollup={rollup}
        selection={selection}
        sessionId={session.id}
        updatedAt={session.updated_at}
        watchText={watchText}
      />
    </div>
  );
}
