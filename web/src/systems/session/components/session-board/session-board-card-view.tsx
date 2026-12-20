import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { SessionBoardCardRollupMark } from "./session-board-card-rollup-mark";
import { SessionBoardCardTitle } from "./session-board-card-title";
import { SessionBoardAlwaysOnCardView } from "./session-board-always-on-card-view";
import { sessionBoardCardSurfaceClassName } from "./session-board-card-surface";
import { isAlwaysOnSession } from "../../lib/always-on-session-view";
import { useContext, type ComponentProps, type MouseEvent, type ReactNode } from "react";
import {
  ArrowRightLeft,
  CornerDownRight,
  GitBranch,
  GitFork,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  GitPullRequestDraft,
  type LucideIcon,
  PencilLine,
} from "@compozy/ui/icons";

import { formatAbsoluteTime, formatRelativeTime, Pill, StateGlyph, Time } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { cn } from "@/lib/utils";
import { ComputerMetaLabel } from "@/systems/computers/components/computer-chip";
import {
  lookupSessionComputer,
  SessionListComputerContext,
  type SessionRowComputerInfo,
} from "../../lib/session-list-computer";
import { sessionComputerOf, sessionRowKeyFor } from "../../lib/session-row-ref";

import type { SessionRuntimeLabel } from "../../types";
import { ENDED_EARLY_ATTENTION, sessionAttentionReason } from "../../lib/session-attention-reason";
import {
  sessionBoardCardLineage,
  sessionBoardCardMeta,
  sessionBoardCardRollup,
  sessionBoardCardStatus,
  sessionBoardCardUnread,
  sessionBoardCardWaiting,
  type SessionBoardCardLineage,
  type SessionBoardCardMeta,
  type SessionBoardCardRollup,
  type SessionBoardCardStatus,
  type SessionBoardPrShape,
} from "../../lib/session-board-card";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { getSessionDisplayTitle, getUntitledSessionTitle } from "../../lib/session-display-title";
import { sessionLaterDetails, sessionLaterSpoken } from "../../lib/session-later";
import { SessionLaterDetails } from "../session-later-details";
import { SessionListProviderMark } from "../session-list/session-list-provider-mark";
import { SESSION_BOARD_CARD_FOOTER_ROW, SESSION_BOARD_CARD_META_ROW } from "./sessions-board-frame";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";

const SHAPE_ICON: Record<SessionBoardPrShape | "branch", LucideIcon> = {
  open: GitPullRequest,
  draft: GitPullRequestDraft,
  merged: GitMerge,
  closed: GitPullRequestClosed,
  branch: GitBranch,
};

/** A child nests under its parent; a fork or continuation names its source with the origin pill's glyph. */
const LINEAGE_ICON: Record<SessionBoardCardLineage["kind"], LucideIcon> = {
  child: CornerDownRight,
  fork: GitFork,
  continue: ArrowRightLeft,
};

type CardIntentHandlers = Pick<
  ComponentProps<"button">,
  "onPointerEnter" | "onPointerLeave" | "onFocus" | "onBlur" | "onTouchStart"
>;

export interface SessionBoardCardViewProps extends CardIntentHandlers {
  session: SessionBoardPayload;
  /** The computer owning this card; omitted falls back to context lookup. */
  computerId?: ComputerId;
  /** All projects: the workspace name, shown in the meta row when the card has no PR. */
  workspaceName?: string | null;
  current?: boolean;
  archived?: boolean;
  /** Follows the PR number in the meta row. */
  metaExtra?: ReactNode;
  /** `metaExtra` in words, for the card's accessible name. */
  linkedMore?: string;
  /** Who started a spawned session; the live card supplies it. */
  creatorBadge?: ReactNode;
  /** Strip the card's outer surface background/shadow when hosted inside an outer card frame. */
  embedded?: boolean;
  /** Suppress the footer child-count rollup when an outer card renders an interactive child disclosure. */
  hideRollup?: boolean;
  /** The provider mark and model label shown beside the agent name. */
  runtime: SessionRuntimeLabel;
  /** The composer holds unsent text for this session (#1052). */
  draft?: boolean;
  onOpen: (session: SessionBoardPayload) => void;
  /**
   * The board selection (`SessionBoardCard`): the card can be selected, so the footer
   * keeps a checkbox's place where the provider mark sits; `mode` while any card is.
   */
  selection?: { selected: boolean; mode: boolean };
  /** Replaces the plain open: a selection gesture, or `onOpen` when the click is not one. */
  onActivate?: (event: MouseEvent<HTMLButtonElement>) => void;
  /** Optional interactive label marks rendered as a sibling above the underlay button for always-on cards. */
  labelsSlot?: ReactNode;
}

/** The card's accessible name: the title, then every fact its rows show, in reading order. */
function sessionBoardCardLabel(
  {
    session,
    lineage,
    title,
    status,
    waiting,
    rollup,
    draft,
    linkedMore,
  }: {
    session: SessionBoardPayload;
    lineage: SessionBoardCardLineage | null;
    title: string;
    status: SessionBoardCardStatus | null;
    waiting: ReturnType<typeof sessionBoardCardWaiting>;
    rollup: SessionBoardCardRollup | null;
    draft: boolean;
    linkedMore: string | undefined;
  },
  locale: Locale = getLocale()
): string {
  return [
    title,
    linkedMore,
    status?.label,
    waiting?.word,
    lineage ? `${lineage.verb} ${lineage.title}` : null,
    rollup
      ? m.session_board_child_count(
          {
            total: rollup.total,
            noun:
              rollup.total === 1
                ? m.session_board_session({}, { locale })
                : m.session_board_sessions_2({}, { locale }),
          },
          { locale }
        )
      : null,
    rollup?.needsYou ? m.session_board_a_child_needs_you({}, { locale }) : null,
    draft ? m.session_board_unsent_draft({}, { locale }) : null,
    sessionLaterSpoken(sessionLaterDetails(session), formatAbsoluteTime, locale),
    formatRelativeTime(session.updated_at),
  ]
    .filter(Boolean)
    .join(", ");
}

function buildSessionBoardCardViewModel(
  {
    session,
    agent,
    workspaceName,
    hideRollup,
    draft,
    linkedMore,
  }: {
    session: SessionBoardPayload;
    agent: ReturnType<typeof useAgentIdentityView>;
    workspaceName: string | null;
    hideRollup: boolean;
    draft: boolean;
    linkedMore: string | undefined;
  },
  locale: Locale = getLocale()
) {
  const title = getSessionDisplayTitle(session, () => (agent.known ? agent.label : null));
  const untitled = title === getUntitledSessionTitle();
  const status = sessionBoardCardStatus(session, undefined, locale);
  const attention =
    session.attention === ENDED_EARLY_ATTENTION
      ? sessionAttentionReason(session, session.badge, locale)
      : null;
  const meta = sessionBoardCardMeta(session, workspaceName);
  const waiting = sessionBoardCardWaiting(session, locale);
  const rollup = hideRollup ? null : sessionBoardCardRollup(session, locale);
  const lineage = sessionBoardCardLineage(session, locale);
  const label = sessionBoardCardLabel(
    {
      session,
      lineage,
      title,
      status,
      waiting,
      rollup,
      draft,
      linkedMore,
    },
    locale
  );
  return { title, untitled, status, attention, meta, waiting, rollup, lineage, label };
}

/**
 * The presentational board card (`_uiux.md` S5): meta + one status, title, then
 * owner, lineage and time, as one button that opens the session. It takes the
 * runtime label and intent-preload handlers as props, so it renders without the
 * query layer; `SessionBoardCard` binds them for the live board.
 */
export function SessionBoardCardView(props: SessionBoardCardViewProps) {
  const locale = useLocale();

  const {
    session,
    computerId,
    workspaceName = null,
    current = false,
    archived = false,
    runtime,
    draft = false,
    onOpen,
    selection,
    onActivate,
    creatorBadge,
    embedded = false,
    hideRollup = false,
    metaExtra,
    linkedMore,
    labelsSlot: _labelsSlot,
    ...intentHandlers
  } = props;
  const selected = selection?.selected === true;
  const effectiveComputerId = computerId ?? sessionComputerOf(session);
  const computer = lookupSessionComputer(
    useContext(SessionListComputerContext),
    session.id,
    effectiveComputerId
  );
  const agent = useAgentIdentityView(session.agent_name.trim(), {
    computerId: effectiveComputerId,
    workspace: session.workspace_id,
    profile: session.profile_name,
  });
  if (isAlwaysOnSession(session)) {
    return (
      <SessionBoardAlwaysOnCardView
        {...props}
        agent={agent}
        computer={computer}
        effectiveComputerId={effectiveComputerId}
        summary={session.instance_summary}
      />
    );
  }
  const view = buildSessionBoardCardViewModel(
    {
      session,
      agent,
      workspaceName,
      hideRollup,
      draft,
      linkedMore,
    },
    locale
  );
  const className = sessionBoardCardSurfaceClassName({
    embedded,
    current,
    archived,
    selected,
    offline: computer?.offline === true,
  });
  return (
    <button
      aria-current={current ? "true" : undefined}
      aria-label={view.label}
      // While a selection is open, activating the card toggles its membership,
      // so the card reads as a toggle button; otherwise it only opens.
      aria-pressed={selection?.mode ? selected : undefined}
      className={className}
      data-archived={archived ? "true" : undefined}
      data-agent-name={session.agent_name}
      data-board-column={session.board_column}
      data-computer-id={remoteDataComputerId(effectiveComputerId)}
      data-computer-offline={computer?.offline ? "true" : undefined}
      data-selected={selected ? "true" : undefined}
      data-session-id={session.id}
      data-session-row-key={sessionRowKeyFor(session, effectiveComputerId)}
      data-testid={`session-board-card-${session.id}`}
      data-workspace-id={session.workspace_id ?? ""}
      onClick={event => (onActivate ? onActivate(event) : onOpen(session))}
      {...intentHandlers}
      title={view.attention?.detail}
      type="button"
    >
      <SessionBoardCardMetaRow
        computer={computer}
        extra={metaExtra}
        meta={view.meta}
        sessionId={session.id}
        status={view.status}
      />
      <SessionBoardCardTitle
        archived={archived}
        sessionId={session.id}
        title={view.title}
        unread={sessionBoardCardUnread(session)}
        untitled={view.untitled}
      />
      <SessionLaterDetails session={session} />
      <SessionBoardCardFooter
        agent={agent}
        creatorBadge={creatorBadge}
        draft={draft}
        lineage={view.lineage}
        rollup={view.rollup}
        runtime={runtime}
        selection={selection}
        session={session}
        waiting={view.waiting}
      />
    </button>
  );
}

function remoteDataComputerId(computerId: ComputerId) {
  return isRemoteComputerId(computerId) ? computerId : undefined;
}

function SessionBoardCardMetaRow({
  computer,
  sessionId,
  meta,
  status,
  extra,
}: {
  computer?: SessionRowComputerInfo;
  sessionId: string;
  meta: SessionBoardCardMeta;
  status: SessionBoardCardStatus | null;
  extra?: ReactNode;
}) {
  if (
    !computer &&
    meta.shape === null &&
    meta.workspaceName === null &&
    status === null &&
    !extra
  ) {
    return null;
  }
  const Icon = meta.shape ? SHAPE_ICON[meta.shape] : null;
  return (
    <span className={SESSION_BOARD_CARD_META_ROW}>
      <span
        className="flex min-w-0 flex-1 items-center gap-1.25 font-mono text-mono-id tracking-mono-id whitespace-nowrap text-subtle tabular-nums"
        data-testid={`session-board-card-meta-${sessionId}`}
      >
        {meta.workspaceName !== null ? (
          <span
            className="min-w-0 truncate font-sans text-eyebrow tracking-eyebrow text-muted-foreground"
            title={meta.workspaceName}
          >
            {meta.workspaceName}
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
        {Icon ? <Icon aria-hidden="true" className="size-3 shrink-0 text-subtle" /> : null}
        {meta.branch ? (
          <span className="min-w-0 truncate" title={meta.branch}>
            {meta.branch}
          </span>
        ) : null}
        {meta.number !== null ? (
          <>
            {meta.branch ? <span aria-hidden="true">·</span> : null}
            <span className="shrink-0 text-fg-2">#{meta.number}</span>
          </>
        ) : null}
        {extra}
      </span>
      {status ? (
        <Pill
          className="ml-auto shrink-0"
          data-testid={`session-board-card-status-${sessionId}`}
          form="plain"
          tone={status.tone}
        >
          <Pill.Dot />
          {status.label}
        </Pill>
      ) : null}
    </span>
  );
}

/** `↳ Parent` for a child; `⑂ Source` for a fork, which is top-level and only names its origin. */
function SessionBoardCardLineageMark({
  lineage,
  sessionId,
}: {
  lineage: SessionBoardCardLineage;
  sessionId: string;
}) {
  const Icon = LINEAGE_ICON[lineage.kind];
  return (
    <span
      className="flex min-w-0 flex-auto items-center gap-1 overflow-hidden"
      data-lineage={lineage.kind}
      data-testid={`session-board-card-parent-${sessionId}`}
      title={`${lineage.verb} ${lineage.title}`}
    >
      <Icon aria-hidden="true" className="size-3 shrink-0" />
      <span className="min-w-0 truncate">{lineage.title}</span>
    </span>
  );
}

function SessionBoardCardFooter({
  agent,
  creatorBadge,
  session,
  lineage,
  runtime,
  rollup,
  waiting,
  selection,
  draft,
}: {
  agent: ReturnType<typeof useAgentIdentityView>;
  session: SessionBoardPayload;
  lineage: SessionBoardCardLineage | null;
  draft: boolean;
  runtime: SessionRuntimeLabel;
  rollup: SessionBoardCardRollup | null;
  waiting: ReturnType<typeof sessionBoardCardWaiting>;
  selection: SessionBoardCardViewProps["selection"];
  creatorBadge: ReactNode;
}) {
  const locale = useLocale();

  const mark = <SessionListProviderMark runtime={runtime} sessionId={session.id} />;
  return (
    <span className={SESSION_BOARD_CARD_FOOTER_ROW}>
      <span className="flex max-w-28 min-w-0 shrink-0 items-center gap-1.25 overflow-hidden">
        {selection ? (
          // The checkbox's place (`SESSION_BOARD_CARD_CHECKBOX`): the mark gives way to it on
          // hover or focus, and while a selection is open, as a list row's badge does.
          <span
            className={cn(
              "grid size-4 shrink-0 place-items-center transition-opacity duration-fast group-focus-within/session-card:opacity-0 group-hover/session-card:opacity-0 motion-reduce:transition-none",
              selection.mode && "opacity-0"
            )}
            data-testid={`session-board-card-mark-slot-${session.id}`}
          >
            {mark}
          </span>
        ) : (
          mark
        )}
        {session.agent_name ? (
          <AgentMark
            aria-hidden="true"
            appearance={agent.appearance}
            data-testid={`session-agent-mark-${session.id}`}
            label={agent.label}
            quietIdle
            size={16}
            state="unknown"
          />
        ) : null}
        <span className="min-w-0 truncate font-medium text-muted-foreground">
          {session.agent_name ? agent.label : null}
        </span>
        {creatorBadge}
      </span>
      {rollup ? <SessionBoardCardRollupMark rollup={rollup} sessionId={session.id} /> : null}
      {lineage ? <SessionBoardCardLineageMark lineage={lineage} sessionId={session.id} /> : null}
      {waiting ? (
        <span
          className="flex min-w-0 items-center gap-1 overflow-hidden whitespace-nowrap text-muted-foreground"
          data-testid={`session-board-card-waiting-${session.id}`}
        >
          <StateGlyph size="sm" state={waiting.glyph} />
          {waiting.word}
        </span>
      ) : null}
      {draft ? (
        <span
          className="flex shrink-0 items-center gap-1 text-muted-foreground"
          data-testid={`session-board-card-draft-${session.id}`}
        >
          <PencilLine aria-hidden="true" className="size-3 text-subtle" />
          {m.session_board_draft({}, { locale })}
        </span>
      ) : null}
      <Time
        className="ml-auto shrink-0 font-mono text-mono-id tracking-mono-id text-faint tabular-nums"
        iso={session.updated_at}
        mode="compact"
      />
    </span>
  );
}
