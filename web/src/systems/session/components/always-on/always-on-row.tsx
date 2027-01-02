import type { Locale } from "@compozy/i18n";
import * as background from "@compozy/i18n/messages/session_background";
import * as list from "@compozy/i18n/messages/session_list";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Archive, Bot, HeartPulse, Pause, Play, RefreshCw } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  agentAvatarStateLabels,
  ContextMenu,
  ContextMenuContent,
  ContextMenuGroup,
  ContextMenuItem,
  ContextMenuLabel,
  ContextMenuSeparator,
  ContextMenuTrigger,
  HoverCard,
  HoverCardTrigger,
  cn,
} from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";
import {
  AgentMark,
  useMarkAgentInstanceSeen,
  agentPauseCopy,
  agentAuthorityCopy,
  agentAvatarAppearance,
  agentInstanceAvatarState,
  agentInstanceDefinitionGone,
  agentInstanceHeldWithoutMain,
  agentInstanceMoving,
  agentInstanceResumeBlocked,
  agentInstancesByUrgency,
  agentScopeLabel,
  type AgentInstancePayload,
} from "@/systems/agent";

import { useAlwaysOnCurrentId } from "../../hooks/use-always-on-current";
import { useAlwaysOnRowActions, type AlwaysOnRowActions } from "../../hooks/use-always-on-row";
import type { SessionListTarget } from "../../types";
import { LazyHeldAgentDialog } from "../agent-move/agent-move-on-demand";
import { AlwaysOnCrewPopover } from "./always-on-crew-popover";
import { AlwaysOnHoverCardContent } from "./always-on-hover-card";

const AVATAR_PX = 30;

const SEAT =
  "grid size-9 shrink-0 cursor-pointer place-items-center rounded-full outline-none transition-[background-color,translate] duration-base hover:-translate-y-0.5 hover:bg-hover focus-visible:shadow-focus-ring motion-reduce:transition-none motion-reduce:hover:translate-y-0";

function spoken(instance: AgentInstancePayload, locale: Locale) {
  const state = agentInstanceAvatarState(instance);
  return [
    instance.label,
    agentScopeLabel(instance.scope, locale),
    ...(state === "unknown" ? [] : [agentAvatarStateLabels(locale)[state]]),
  ].join(" · ");
}

function SeatMenu({
  instance,
  actions,
  computerId,
}: {
  instance: AgentInstancePayload;
  actions: AlwaysOnRowActions;
  computerId?: ComputerId;
}) {
  const locale = useLocale();
  const markSeen = useMarkAgentInstanceSeen(computerId);
  const paused = instance.state === "paused";
  const moving = agentInstanceMoving(instance);
  const reason = agentPauseCopy(instance, locale);
  const authority = agentAuthorityCopy(instance, locale);
  return (
    <ContextMenuContent className="w-64">
      <ContextMenuGroup>
        <ContextMenuLabel>
          {instance.label} · {agentScopeLabel(instance.scope, locale)}
        </ContextMenuLabel>
        {reason ? <p className="px-2 pb-1.5 text-eyebrow text-subtle">{reason}</p> : null}
        {authority ? <p className="px-2 pb-1.5 text-eyebrow text-warning">{authority}</p> : null}
      </ContextMenuGroup>
      <ContextMenuSeparator />
      {actions.canManage && instance.attention_dismissible ? (
        <ContextMenuItem disabled={markSeen.isPending} onClick={() => markSeen.mutate(instance)}>
          {background.session_background_mark_as_seen({}, { locale })}
        </ContextMenuItem>
      ) : null}
      {actions.canManage ? (
        <ContextMenuItem disabled={moving} onClick={() => actions.checkNow(instance)}>
          <RefreshCw aria-hidden="true" />
          {list.session_list_check_now({}, { locale })}
        </ContextMenuItem>
      ) : null}
      {actions.canManage ? (
        <ContextMenuItem
          disabled={paused && agentInstanceResumeBlocked(instance)}
          onClick={() => actions.togglePause(instance)}
        >
          {paused ? <Play aria-hidden="true" /> : <Pause aria-hidden="true" />}
          {paused
            ? background.session_background_resume({}, { locale })
            : background.session_background_pause({}, { locale })}
        </ContextMenuItem>
      ) : null}
      {actions.canNavigateToAgent && !agentInstanceDefinitionGone(instance) ? (
        <>
          <ContextMenuItem onClick={() => void actions.openAgent(instance)}>
            <Bot aria-hidden="true" />
            {background.session_background_open_agent({}, { locale })}
          </ContextMenuItem>
          <ContextMenuItem onClick={() => void actions.openCheckIns(instance)}>
            <HeartPulse aria-hidden="true" />
            {background.session_background_heartbeat({}, { locale })}
          </ContextMenuItem>
        </>
      ) : null}
      {actions.canManage ? (
        <ContextMenuItem disabled={moving} onClick={() => actions.archive(instance)}>
          <Archive aria-hidden="true" />
          {background.session_background_archive({}, { locale })}
        </ContextMenuItem>
      ) : null}
    </ContextMenuContent>
  );
}

function Seat({
  instance,
  surface,
  current,
  actions,
  computerId,
  onOpen,
}: {
  instance: AgentInstancePayload;
  surface: string;
  current: boolean;
  actions: AlwaysOnRowActions;
  computerId?: ComputerId;
  onOpen: (instance: AgentInstancePayload) => void;
}) {
  const locale = useLocale();
  return (
    <ContextMenu>
      <HoverCard>
        <ContextMenuTrigger
          render={
            <HoverCardTrigger
              render={
                <button
                  aria-current={current ? "page" : undefined}
                  aria-label={spoken(instance, locale)}
                  className={cn(SEAT, current && "bg-selected hover:bg-selected")}
                  data-testid={`always-on-seat-${instance.id}`}
                  onClick={() => onOpen(instance)}
                  type="button"
                />
              }
            />
          }
        >
          <AgentMark
            appearance={agentAvatarAppearance(instance.resolved_appearance, instance.agent_name)}
            label={instance.label}
            provider={instance.provider}
            quietIdle
            scope={agentScopeLabel(instance.scope, locale)}
            size={AVATAR_PX}
            state={agentInstanceAvatarState(instance)}
            surfaceClassName={surface}
          />
        </ContextMenuTrigger>
        <AlwaysOnHoverCardContent
          instance={instance}
          computerId={computerId}
          canManage={actions.canManage}
          canOpen={actions.canOpen}
          onOpen={() => onOpen(instance)}
          onTogglePause={() => actions.togglePause(instance)}
        />
      </HoverCard>
      <SeatMenu actions={actions} computerId={computerId} instance={instance} />
    </ContextMenu>
  );
}

export interface AlwaysOnRowProps {
  instances: readonly AgentInstancePayload[];
  onOpenSession: (session: SessionListTarget) => void;
  currentSessionId?: string | null;
  computerId?: ComputerId;
  /** Agents seated before the rest move into `+N`. */
  limit?: number;
  label?: ReactNode;
  /** The surface the avatars' badges cut into. */
  surface?: string;
  /** The scope's name, for the crew popover's title; "this list" when omitted. */
  scopeName?: string;
  className?: string;
}

/**
 * The avatar strip (#2471 US-005, restored from before #2352): the agents who live in a scope,
 * large enough to read a face, most urgent first, so anyone who needs you leads the row. Each opens
 * a card on hover or focus; `+N` opens the crew.
 */
export function AlwaysOnRow(props: AlwaysOnRowProps) {
  // No instances means no row, and nothing here reads the router or a mutation.
  return props.instances.length === 0 ? null : <AlwaysOnSeats {...props} />;
}

function AlwaysOnSeats({
  instances,
  onOpenSession,
  currentSessionId,
  computerId,
  limit = 6,
  label,
  surface = "ring-sunken",
  scopeName,
  className,
}: AlwaysOnRowProps) {
  const locale = useLocale();
  const actions = useAlwaysOnRowActions(onOpenSession, computerId);
  // The agent whose session is open, through its main session or a side chat or child under it.
  const currentId = useAlwaysOnCurrentId(instances, currentSessionId, computerId);
  const [heldId, setHeldId] = useState<string | null>(null);
  const held = instances.find(row => row.id === heldId && agentInstanceHeldWithoutMain(row));
  // A copy that a move holds has no conversation to open, so its face opens the move.
  const open = (instance: AgentInstancePayload) => {
    if (!agentInstanceHeldWithoutMain(instance)) void actions.open(instance);
    else if (actions.canManage) setHeldId(instance.id);
  };
  const ordered = agentInstancesByUrgency(instances);
  const shown = ordered.slice(0, limit);
  const hidden = ordered.length - shown.length;
  return (
    <div
      aria-label={m.session_sidebar_always_on_agents({}, { locale })}
      className={cn("flex min-w-0 items-center gap-1", className)}
      data-current={currentId ? "true" : undefined}
      data-testid="always-on-row"
      role="toolbar"
    >
      {label}
      {shown.map(instance => (
        <Seat
          actions={actions}
          computerId={computerId}
          current={instance.id === currentId}
          instance={instance}
          key={instance.id}
          onOpen={open}
          surface={surface}
        />
      ))}
      {hidden > 0 ? (
        <AlwaysOnCrewPopover
          currentId={currentId}
          currentInside={currentId !== undefined && !shown.some(({ id }) => id === currentId)}
          hidden={hidden}
          computerId={computerId}
          canManage={actions.canManage}
          instances={instances}
          onOpen={open}
          scopeName={scopeName ?? m.session_sidebar_always_on_this_list({}, { locale })}
        />
      ) : null}
      {held ? (
        <LazyHeldAgentDialog
          computerId={computerId}
          instance={held}
          onClose={() => setHeldId(null)}
          onOpenSession={onOpenSession}
        />
      ) : null}
    </div>
  );
}
