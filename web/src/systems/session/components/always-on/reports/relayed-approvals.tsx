import { pendingInteractionPermission } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
/**
 * S11: asks from sessions this agent started, on its main session. Answering here is the same as
 * answering there: decisions go to the original session and request.
 */
import { Check, ShieldQuestion, X } from "@compozy/ui/icons";
import { useState } from "react";

import { AgentAvatar, Marker, Receipt } from "@compozy/ui";

import { inlineMessage } from "@/lib/inline-message";
import { isSingular } from "@/lib/plural";
import type { AgentInstancePayload } from "@/systems/agent";
import { profileSpriteUrl } from "@/systems/profiles";

import { usePermissionAsk } from "../../../hooks/use-permission-ask";
import { usePermissionDock } from "../../../hooks/use-permission-dock";
import { useRelayedAsks } from "../../../hooks/use-relayed-asks";
import { useSession } from "../../../hooks/use-sessions";
import { countWord } from "../../../lib/session-away";
import type { SessionPendingInteraction } from "../../../types";
import { PermissionDockView } from "../../permission-dock-view";
import { reportAgent } from "../../../lib/session-report-identity";

function waitsMore(expiresAt: string | undefined, now: number, locale: Locale) {
  const left = expiresAt ? Date.parse(expiresAt) - now : Number.NaN;
  if (!Number.isFinite(left) || left <= 0) return null;
  const minutes = Math.ceil(left / 60_000);
  const hours = Math.floor(minutes / 60);
  return hours > 0
    ? m.session_background_waits_hours_h_detail1_m_more(
        { hours, detail1: minutes % 60 },
        { locale }
      )
    : m.session_background_waits_minutes_m_more({ minutes }, { locale });
}

function RelayedAsk({
  ask,
  countLabel,
  instances,
  onDecided,
  workspaceId,
}: {
  ask: SessionPendingInteraction;
  countLabel: string | null;
  instances: readonly AgentInstancePayload[];
  onDecided: (receipt: { allowed: boolean; subject: string; agent: string }) => void;
  workspaceId: string;
}) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const { permission, isReach, place, terminalDetail } = usePermissionAsk(
    pendingInteractionPermission(ask)
  );
  const { data: session } = useSession(ask.session_id);
  const name = session?.agent_name ?? "";
  const agent = reportAgent(
    instances.find(
      candidate =>
        candidate.agent_name === name &&
        candidate.workspace_id === session?.workspace_id &&
        candidate.profile_id === session?.profile_id
    ),
    name || m.session_background_an_agent({}, { locale })
  );
  const [now] = useState(() => Date.now());
  const subject = ask.title ?? null;
  const canDecide = !!session || !isRemoteComputerId(computerId);
  const {
    decide,
    decisionOptions,
    isResolved,
    isSubmitting,
    subject: action,
  } = usePermissionDock({
    permission,
    sessionId: ask.session_id,
    workspaceId: session ? (session.workspace_id ?? "") : workspaceId,
    enabled: canDecide,
    onResolved: decision =>
      onDecided({
        allowed: decision.startsWith("allow"),
        subject: subject ?? m.session_background_this_request({}, { locale }),
        agent: agent.label,
      }),
  });
  if (isResolved) return null;
  const wait = waitsMore(ask.expires_at ?? undefined, now, locale);
  const where = session?.name?.trim() || m.session_background_another_session({}, { locale });
  return (
    <PermissionDockView
      agentName={agent.label}
      asker={
        <AgentAvatar
          appearance={agent.appearance}
          label={agent.label}
          provider={agent.provider}
          quietIdle
          size={32}
          spriteUrl={profileSpriteUrl}
          surfaceClassName="ring-card"
        />
      }
      countLabel={countLabel}
      decide={decide}
      decisionOptions={canDecide ? decisionOptions : []}
      isSubmitting={isSubmitting}
      origin={
        <span className="truncate text-small-body text-muted-foreground">
          {m.session_background_in({}, { locale })} {where}
          {wait ? ` · ${wait}` : ""}
        </span>
      }
      permission={permission}
      place={place}
      // A reach question already leads with its place, so its body shows only the action.
      subject={isReach ? action : subject}
      terminalDetail={terminalDetail}
    />
  );
}

export function RelayedApprovalDock({
  sessionId,
  workspaceId,
}: {
  sessionId: string;
  workspaceId: string;
}) {
  const locale = useLocale();

  const { asks, instances } = useRelayedAsks(sessionId, workspaceId);
  const [answered, setAnswered] = useState<
    readonly { id: string; allowed: boolean; subject: string; agent: string }[]
  >([]);
  const waiting = asks.filter(
    (ask: SessionPendingInteraction) => !answered.some(row => row.id === ask.interaction_id)
  );
  const ask = waiting[0];
  if (!ask && answered.length === 0) return null;
  const position = answered.length + 1;
  const total = answered.length + waiting.length;
  return (
    <div className="flex flex-col gap-2">
      {answered.map(row => (
        <Receipt
          icon={row.allowed ? <Check aria-hidden="true" /> : <X aria-hidden="true" />}
          key={row.id}
          tone={row.allowed ? "allowed" : "rejected"}
        >
          {row.allowed
            ? m.session_background_you_allowed({}, { locale })
            : m.session_background_you_declined({}, { locale })}{" "}
          <code>{row.subject}</code> {m.session_background_for({}, { locale })} <b>{row.agent}</b>
        </Receipt>
      ))}
      {ask ? (
        <RelayedAsk
          ask={ask}
          countLabel={
            total > 1
              ? m.session_background_position_of_total({ position, total }, { locale })
              : null
          }
          instances={instances}
          key={ask.interaction_id}
          onDecided={receipt =>
            setAnswered(rows => [...rows, { id: ask.interaction_id, ...receipt }])
          }
          workspaceId={workspaceId}
        />
      ) : null}
    </div>
  );
}

export function RelayedWaitingMarker({
  sessionId,
  workspaceId,
}: {
  sessionId: string;
  workspaceId: string;
}) {
  const locale = useLocale();

  const { asks, instance } = useRelayedAsks(sessionId, workspaceId);
  if (!instance || asks.length === 0) return null;
  const singular = isSingular(asks.length, locale);
  const count = countWord(asks.length, locale);
  const agent = instance.label;
  return (
    <Marker icon={<ShieldQuestion aria-hidden="true" className="size-3" />}>
      {inlineMessage(
        requests =>
          singular
            ? m.session_background_requests_waiting_one({ requests, agent }, { locale })
            : m.session_background_requests_waiting_other({ requests, agent }, { locale }),
        <b>
          {singular
            ? m.session_background_requests_count_one({ count }, { locale })
            : m.session_background_requests_count_other({ count }, { locale })}
        </b>
      )}
    </Marker>
  );
}
