import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import {
  type AgentAvatarAppearance,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";
import { characterEntryOf } from "@compozy/ui/agent-looks";
import { useSelector } from "@xstate/store-react";
import { memo, use, type ReactNode } from "react";

import { isSingular } from "@/lib/plural";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import type { SessionWindowDrawerStore } from "@/systems/session/contexts/session-window-drawer-store";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import {
  type AgentMessageIndex,
  type AgentMessageMark as AgentMessageMarkData,
  type AgentMessagePeer,
} from "@/systems/session/lib/agent-message-types";

import {
  getDeletedSessionLabel,
  peerComputerName,
  sessionPartyFace,
  type SessionMessageParty,
} from "../session-messages/session-message-party";
import { useSessionLabel } from "../session-messages/use-session-label";
import { SubagentAvatar } from "../subagents/subagent-avatar";

const MAX_VISIBLE_FACES = 6;
const MAX_FACE_DOTS = 4;

/** Resets both contexts for nested transcripts and inherited conversations so they render cards. */
export function WithoutAgentMessages({ children }: { children: ReactNode }) {
  return (
    <AgentMessagesDrawerContext value={null}>
      <AgentMessageIndexContext value={null}>{children}</AgentMessageIndexContext>
    </AgentMessagesDrawerContext>
  );
}

export interface AgentMessageMarkFaceSummary {
  peerKey: string;
  peer: AgentMessagePeer;
  firstItemKey: string;
  count: number;
}

export interface AgentMessageMarkSummary {
  firstItemKey: string;
  total: number;
  failedCount: number;
  visibleFaces: readonly AgentMessageMarkFaceSummary[];
  overflowCount: number;
}

function markPeerKey(peer: AgentMessagePeer): string {
  const computer = peer.computerId
    ? `id:${peer.computerId}`
    : peer.computerName
      ? `name:${peer.computerName}`
      : "";
  return `${computer}\u001f${peer.sessionId}`;
}

/** Summarizes a mark's messages in first-seen session order (one face per session, max 6). */
export function summarizeAgentMessageMark(
  mark: AgentMessageMarkData,
  index: AgentMessageIndex
): AgentMessageMarkSummary {
  const faces: AgentMessageMarkFaceSummary[] = [];
  const byPeer = new Map<string, AgentMessageMarkFaceSummary>();
  let total = 0;
  let failedCount = 0;
  for (const key of mark.itemKeys) {
    const item = index.itemByKey.get(key);
    if (!item) continue;
    total += 1;
    if (item.send === "failed") failedCount += 1;
    for (const peer of item.peers) {
      const peerKey = markPeerKey(peer);
      const existing = byPeer.get(peerKey);
      if (existing) {
        existing.count += 1;
      } else {
        const entry: AgentMessageMarkFaceSummary = {
          peerKey,
          peer,
          firstItemKey: item.key,
          count: 1,
        };
        byPeer.set(peerKey, entry);
        faces.push(entry);
      }
    }
  }
  return {
    firstItemKey: mark.itemKeys[0] ?? "",
    total,
    failedCount,
    visibleFaces: faces.slice(0, MAX_VISIBLE_FACES),
    overflowCount: Math.max(0, faces.length - MAX_VISIBLE_FACES),
  };
}

function appearanceDotColor(appearance: AgentAvatarAppearance | null): string {
  if (!appearance) return "var(--color-fg-2)";
  const base =
    appearance.color ??
    (appearance.avatar === "character" ? characterEntryOf(appearance.character)?.color : undefined);
  return base ? `color-mix(in oklab, ${base} 66%, var(--color-fg))` : "var(--color-fg-2)";
}

function markFaceLabel(party: SessionMessageParty, count: number, locale: Locale): string {
  const countText = count.toLocaleString(locale);
  const singular = isSingular(count, locale);
  if (party.pending) {
    return (
      singular ? m.transcript_messages_agent_count_one : m.transcript_messages_agent_count_other
    )({ count: countText }, { locale });
  }
  const baseTitle = party.title ?? getDeletedSessionLabel({}, { locale });
  const title = party.computer
    ? m.transcript_messages_phrase_on_computer(
        { phrase: baseTitle, computer: peerComputerName(party.computer, locale) },
        { locale }
      )
    : baseTitle;
  return (singular ? m.transcript_messages_agent_face_one : m.transcript_messages_agent_face_other)(
    { title, count: countText },
    { locale }
  );
}

function markCountLabel(total: number, overflowCount: number, locale: Locale): string {
  const count = total.toLocaleString(locale);
  const singular = isSingular(total, locale);
  if (overflowCount > 0) {
    const more = overflowCount.toLocaleString(locale);
    return (
      singular
        ? m.transcript_messages_agent_more_count_one
        : m.transcript_messages_agent_more_count_other
    )({ more, count }, { locale });
  }
  return (
    singular ? m.transcript_messages_agent_count_one : m.transcript_messages_agent_count_other
  )({ count }, { locale });
}

function markNotSentLabel(failedCount: number, locale: Locale): string {
  const count = failedCount.toLocaleString(locale);
  return (
    isSingular(failedCount, locale)
      ? m.transcript_messages_agent_not_sent_one
      : m.transcript_messages_agent_not_sent_other
  )({ count }, { locale });
}

export interface AgentMessageMarkFaceItem {
  key: string;
  party: SessionMessageParty;
  count: number;
  firstItemKey: string;
}

function MarkFaceButton({
  party,
  count,
  firstItemKey,
  onSelect,
}: {
  party: SessionMessageParty;
  count: number;
  firstItemKey: string;
  onSelect: () => void;
}) {
  const locale = useLocale();
  const deleted = !party.pending && party.title === null;
  const face = deleted ? null : sessionPartyFace(party);
  const usesAgentMark = !deleted && !party.alwaysOn && Boolean(face?.agent);
  const identity = useAgentIdentityView(face?.agent ?? "", {
    ...face?.agentScope,
    enabled: usesAgentMark && Boolean(face?.agentScope?.enabled),
  });
  const appearance = deleted
    ? null
    : (party.alwaysOn?.appearance ?? (usesAgentMark ? identity.appearance : null));
  const dotColor = appearanceDotColor(appearance);
  const dotCount = Math.min(MAX_FACE_DOTS, Math.max(1, count));
  const label = markFaceLabel(party, count, locale);

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            type="button"
            data-testid="agent-message-face"
            data-item-key={firstItemKey}
            aria-label={label}
            aria-busy={party.pending || undefined}
            onClick={onSelect}
            className="flex h-9 w-7 cursor-pointer flex-col items-center justify-center gap-1 rounded-md outline-none transition-colors duration-fast hover:bg-surface-2 focus-visible:shadow-focus-ring"
          />
        }
      >
        <span aria-hidden="true" className="inline-flex size-5 items-center justify-center">
          {deleted ? (
            <SubagentAvatar agent={null} provider={null} size="sm" surface="canvas" />
          ) : party.alwaysOn ? (
            <AgentMark
              aria-hidden="true"
              appearance={party.alwaysOn.appearance}
              label={party.alwaysOn.label}
              quietIdle
              size={20}
              state="unknown"
            />
          ) : usesAgentMark ? (
            <AgentMark
              aria-hidden="true"
              appearance={identity.appearance}
              label={identity.label}
              quietIdle
              size={20}
              state="unknown"
            />
          ) : (
            <SubagentAvatar
              agent={null}
              provider={face?.provider ?? null}
              size="sm"
              surface="canvas"
            />
          )}
        </span>
        <span aria-hidden="true" className="flex h-0.75 items-center gap-0.5">
          {Array.from({ length: dotCount }, (_, dotIndex) => (
            <span
              key={dotIndex}
              className="size-0.75 rounded-pill"
              style={{ backgroundColor: dotColor }}
            />
          ))}
        </span>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

function ResolvedMarkFaceButton({
  face,
  onSelect,
}: {
  face: AgentMessageMarkFaceSummary;
  onSelect: (itemKey: string) => void;
}) {
  const context = useSessionRuntimeRenderContext();
  const party = useSessionLabel({
    sessionId: face.peer.sessionId,
    workspaceId: face.peer.workspaceId,
    currentWorkspaceId: context?.workspaceId ?? "",
    agentName: face.peer.agentName,
    titleAtSend: face.peer.titleAtSend,
    address: face.peer,
  });
  return (
    <MarkFaceButton
      party={party}
      count={face.count}
      firstItemKey={face.firstItemKey}
      onSelect={() => onSelect(face.firstItemKey)}
    />
  );
}

function AgentMessageMarkFrame({
  anchor,
  firstItemKey,
  total,
  overflowCount,
  failedCount,
  open,
  onToggle,
  faces,
  className,
}: {
  anchor: string;
  firstItemKey: string;
  total: number;
  overflowCount: number;
  failedCount: number;
  open: boolean;
  onToggle: () => void;
  faces: ReactNode;
  className?: string;
}) {
  const locale = useLocale();
  const countText = markCountLabel(total, overflowCount, locale);
  const notSentText = failedCount > 0 ? markNotSentLabel(failedCount, locale) : null;

  return (
    <div
      data-testid="agent-message-mark"
      data-anchor={anchor}
      className={cn("flex w-full min-w-0 items-center gap-3", className)}
    >
      {faces ? <div className="-ml-1 flex shrink-0 items-center">{faces}</div> : null}
      <button
        type="button"
        data-testid="agent-message-count"
        data-item-key={firstItemKey}
        aria-expanded={open}
        onClick={onToggle}
        className="group flex h-9 min-w-0 flex-1 cursor-pointer items-center gap-3 rounded-md text-left outline-none focus-visible:shadow-focus-ring"
      >
        <span
          className={cn(
            "flex shrink-0 items-center gap-1.5 text-transcript-meta font-normal tabular-nums transition-colors duration-fast group-hover:text-fg",
            open ? "text-fg" : "text-muted-foreground"
          )}
        >
          <span>{countText}</span>
          {notSentText ? (
            <>
              <span aria-hidden="true" className="text-faint">
                ·
              </span>
              <span data-testid="agent-message-not-sent" className="text-destructive">
                {notSentText}
              </span>
            </>
          ) : null}
        </span>
        <span
          aria-hidden="true"
          className={cn(
            "h-px flex-1 transition-colors duration-fast group-hover:bg-line-strong",
            open ? "bg-line-strong" : "bg-line"
          )}
        />
      </button>
    </div>
  );
}

export interface AgentMessageMarkViewProps {
  anchor: string;
  firstItemKey: string;
  faces: readonly AgentMessageMarkFaceItem[];
  total: number;
  overflowCount?: number;
  failedCount?: number;
  open: boolean;
  onToggle: () => void;
  onSelectFace: (itemKey: string) => void;
}

/** Pure presentational mark for stories and tests with pre-resolved parties. */
export function AgentMessageMarkView({
  anchor,
  firstItemKey,
  faces,
  total,
  overflowCount = 0,
  failedCount = 0,
  open,
  onToggle,
  onSelectFace,
}: AgentMessageMarkViewProps) {
  return (
    <AgentMessageMarkFrame
      anchor={anchor}
      firstItemKey={firstItemKey}
      total={total}
      overflowCount={overflowCount}
      failedCount={failedCount}
      open={open}
      onToggle={onToggle}
      faces={
        faces.length > 0
          ? faces.map(face => (
              <MarkFaceButton
                key={face.key}
                party={face.party}
                count={face.count}
                firstItemKey={face.firstItemKey}
                onSelect={() => onSelectFace(face.firstItemKey)}
              />
            ))
          : null
      }
    />
  );
}

function BoundAgentMessageMark({
  mark,
  drawer,
  index,
  className,
}: {
  mark: AgentMessageMarkData;
  drawer: SessionWindowDrawerStore;
  index: AgentMessageIndex;
  className?: string;
}) {
  const open = useSelector(
    drawer,
    snapshot =>
      snapshot.context.messages.visibleKey !== null &&
      index.markOfItem.get(snapshot.context.messages.visibleKey)?.anchor === mark.anchor
  );
  const summary = summarizeAgentMessageMark(mark, index);
  if (summary.total === 0) return null;

  const handleToggle = () => {
    if (open) {
      drawer.trigger.messagesHidden();
      return;
    }
    drawer.trigger.messagesShown({ itemKey: summary.firstItemKey, ring: false });
  };

  const handleSelectFace = (itemKey: string) => {
    drawer.trigger.messagesShown({ itemKey, ring: true });
  };

  return (
    <AgentMessageMarkFrame
      anchor={mark.anchor}
      firstItemKey={summary.firstItemKey}
      total={summary.total}
      overflowCount={summary.overflowCount}
      failedCount={summary.failedCount}
      open={open}
      onToggle={handleToggle}
      className={className}
      faces={
        summary.visibleFaces.length > 0
          ? summary.visibleFaces.map(face => (
              <ResolvedMarkFaceButton key={face.peerKey} face={face} onSelect={handleSelectFace} />
            ))
          : null
      }
    />
  );
}

/**
 * One mark replacing a run of agent messages in a session window transcript (`_uiux.md` S1).
 * Reads only the drawer boolean for its own mark so scrolling in the drawer re-renders at most
 * the two marks whose open state flips, and streaming tokens keep the same index object.
 */
export const AgentMessageMark = memo(function AgentMessageMark({
  mark,
  className,
}: {
  mark: AgentMessageMarkData;
  className?: string;
}) {
  const drawer = use(AgentMessagesDrawerContext);
  const index = use(AgentMessageIndexContext);
  if (!drawer || !index) return null;
  return <BoundAgentMessageMark mark={mark} drawer={drawer} index={index} className={className} />;
});
