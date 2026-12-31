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
} from "@/systems/session/lib/agent-message-types";

import {
  markCountAriaLabel,
  markCountLabel,
  markFaceLabel,
  markNotSentLabel,
  summarizeAgentMessageMark,
  type AgentMessageMarkFaceItem,
} from "./agent-message-mark-summary";
import { useResolvedMarkFaces } from "./hooks/use-resolved-mark-faces";

import {
  sessionPartyFace,
  type SessionMessageParty,
} from "../session-messages/session-message-party";
import { SubagentAvatar } from "../subagents/subagent-avatar";

export type { AgentMessageMarkFaceItem } from "./agent-message-mark-summary";

const MAX_FACE_DOTS = 4;

/** Resets both contexts for nested transcripts and inherited conversations so they render cards. */
export function WithoutAgentMessages({ children }: { children: ReactNode }) {
  return (
    <AgentMessagesDrawerContext value={null}>
      <AgentMessageIndexContext value={null}>{children}</AgentMessageIndexContext>
    </AgentMessagesDrawerContext>
  );
}

function appearanceDotColor(appearance: AgentAvatarAppearance | null): string {
  if (!appearance) return "var(--color-fg-2)";
  const base =
    appearance.color ??
    (appearance.avatar === "character" ? characterEntryOf(appearance.character)?.color : undefined);
  return base ? `color-mix(in oklab, ${base} 66%, var(--color-fg))` : "var(--color-fg-2)";
}

type SessionPartyFace = ReturnType<typeof sessionPartyFace>;

interface MarkFaceTarget {
  deleted: boolean;
  agent: string;
  agentScope: SessionPartyFace["agentScope"];
  usesAgentMark: boolean;
  provider: SessionPartyFace["provider"];
}

function markFaceTarget(party: SessionMessageParty): MarkFaceTarget {
  if (!party.pending && party.title === null) {
    return {
      deleted: true,
      agent: "",
      agentScope: undefined,
      usesAgentMark: false,
      provider: null,
    };
  }
  const face = sessionPartyFace(party);
  const agent = face.agent ?? "";
  return {
    deleted: false,
    agent,
    agentScope: face.agentScope,
    usesAgentMark: !party.alwaysOn && agent.length > 0,
    provider: face.provider ?? null,
  };
}

function markFaceAppearance(
  target: MarkFaceTarget,
  party: SessionMessageParty,
  identity: ReturnType<typeof useAgentIdentityView>
): AgentAvatarAppearance | null {
  if (target.deleted) return null;
  if (party.alwaysOn) return party.alwaysOn.appearance;
  return target.usesAgentMark ? identity.appearance : null;
}

function MarkFaceAvatar({
  target,
  party,
  identity,
}: {
  target: MarkFaceTarget;
  party: SessionMessageParty;
  identity: ReturnType<typeof useAgentIdentityView>;
}) {
  if (target.deleted) {
    return <SubagentAvatar agent={null} provider={null} size="sm" surface="canvas" />;
  }
  if (party.alwaysOn) {
    return (
      <AgentMark
        aria-hidden="true"
        appearance={party.alwaysOn.appearance}
        label={party.alwaysOn.label}
        quietIdle
        size={20}
        state="unknown"
      />
    );
  }
  if (target.usesAgentMark) {
    return (
      <AgentMark
        aria-hidden="true"
        appearance={identity.appearance}
        label={identity.label}
        quietIdle
        size={20}
        state="unknown"
      />
    );
  }
  return <SubagentAvatar agent={null} provider={target.provider} size="sm" surface="canvas" />;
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
  const target = markFaceTarget(party);
  const identity = useAgentIdentityView(target.agent, {
    ...target.agentScope,
    enabled: target.usesAgentMark && Boolean(target.agentScope?.enabled),
  });
  const dotColor = appearanceDotColor(markFaceAppearance(target, party, identity));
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
          <MarkFaceAvatar target={target} party={party} identity={identity} />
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

function AgentMessageMarkFrame({
  anchor,
  firstItemKey,
  faces,
  total,
  overflowCount,
  failedCount,
  open,
  onToggle,
  onSelectFace,
  className,
}: {
  anchor: string;
  firstItemKey: string;
  faces: readonly AgentMessageMarkFaceItem[];
  total: number;
  overflowCount: number;
  failedCount: number;
  open: boolean;
  onToggle: () => void;
  onSelectFace: (itemKey: string) => void;
  className?: string;
}) {
  const locale = useLocale();
  const countText = markCountLabel(total, overflowCount, locale);
  const notSentText = failedCount > 0 ? markNotSentLabel(failedCount, locale) : null;
  const parties = faces.map(face => face.party);
  const countAriaLabel = markCountAriaLabel(parties, total, overflowCount, failedCount, locale);
  const hasPendingPeer = parties.some(party => party.pending);

  return (
    <div
      data-testid="agent-message-mark"
      data-anchor={anchor}
      className={cn("flex w-full min-w-0 items-center gap-3", className)}
    >
      {faces.length > 0 ? (
        <div className="-ml-1 flex shrink-0 items-center">
          {faces.map(face => (
            <MarkFaceButton
              key={face.key}
              party={face.party}
              count={face.count}
              firstItemKey={face.firstItemKey}
              onSelect={() => onSelectFace(face.firstItemKey)}
            />
          ))}
        </div>
      ) : null}
      <button
        type="button"
        data-testid="agent-message-count"
        data-item-key={firstItemKey}
        aria-label={countAriaLabel}
        aria-busy={hasPendingPeer || undefined}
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
      faces={faces}
      total={total}
      overflowCount={overflowCount}
      failedCount={failedCount}
      open={open}
      onToggle={onToggle}
      onSelectFace={onSelectFace}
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
  const context = useSessionRuntimeRenderContext();
  const summary = summarizeAgentMessageMark(mark, index);
  const faces = useResolvedMarkFaces(summary.visibleFaces, context?.workspaceId ?? "");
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
      faces={faces}
      total={summary.total}
      overflowCount={summary.overflowCount}
      failedCount={summary.failedCount}
      open={open}
      onToggle={handleToggle}
      onSelectFace={handleSelectFace}
      className={className}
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
