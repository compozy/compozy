import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isEarlierQuestion } from "@compozy/client-core";
import { Skeleton, Time } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";

// Deep imports: the session barrel reaches this system through the window, so a barrel edge
// here would close a cycle.
import { AgentMark } from "@/systems/agent/components/agent-mark";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { PermissionDock } from "@/systems/session/components/permission-dock";
import { SessionQuestionnaireDock } from "@/systems/session/components/session-questionnaire";
import { usePendingPermission } from "@/systems/session/hooks/use-pending-permission";
import { useClosedQuestionnaire } from "@/systems/session/hooks/use-session-questionnaire";
import { questionFromInteraction } from "@/systems/session/lib/earlier-questions";
import { sessionClarificationsOptions } from "@/systems/session/lib/query-options";
import type { SessionPayload, SessionPendingInteraction } from "@/systems/session/types";

import { isBrowserSignIn, type PanelAttentionAsk } from "../../lib/panel-attention";
import { AttentionSignIn } from "./attention-sign-in";

/** A question that the session read model lists before its clarification read has it. */
const CLARIFICATION_CATCH_UP_MS = 2_000;

interface AskControlProps {
  ask: SessionPendingInteraction;
  workspaceId: string;
  countLabel: string | null;
  onResolved: () => void;
}

/**
 * Who asks and how long the ask waits: relative time, because it waits for the operator. An
 * always-on agent and a session without a name show the face of the agent. A session with its own
 * name is a member, and keeps the face that the other blocks draw from that name.
 */
function AskOrigin({
  session,
  name,
  since,
  first,
}: {
  session: SessionPayload;
  name: string;
  since: string;
  first: boolean;
}) {
  const agent = useAgentIdentityView(session.agent_name, {
    computerId: useCurrentComputerId(),
    workspace: session.workspace_id,
    profile: session.profile_name,
  });
  const isMember = Boolean(session.name?.trim()) && !session.instance_id;
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-micro text-subtle">
      <AgentMark
        appearance={isMember ? { avatar: "generated", seed: name } : agent.appearance}
        className="shrink-0"
        label={name}
        quietIdle
        size={20}
        state={first ? "needs-you" : "idle"}
      />
      <span className="min-w-0 truncate font-medium text-fg-2">{name}</span>
      <span aria-hidden="true">·</span>
      <Time className="shrink-0" iso={since} />
    </span>
  );
}

/** The session's own clarification dock, answered on the session that asked. */
function AttentionQuestion({
  ask,
  agentName,
  workspaceId,
  countLabel,
  onResolved,
}: AskControlProps & { agentName: string }) {
  const computerId = useCurrentComputerId();
  const requestId = ask.provider_request_id;
  const closed = useClosedQuestionnaire(requestId);
  // The clarification read has only the questions of a live turn.
  const earlier = isEarlierQuestion(ask) ? questionFromInteraction(ask, agentName) : null;
  const { data } = useQuery({
    ...sessionClarificationsOptions(workspaceId, ask.session_id, earlier === null, computerId),
    refetchInterval: query =>
      closed || query.state.data?.some(row => row.request_id === requestId)
        ? false
        : CLARIFICATION_CATCH_UP_MS,
  });
  const clarification = closed ?? earlier ?? data?.find(row => row.request_id === requestId);
  if (!clarification) return <Skeleton className="h-24 w-full rounded-lg" />;
  return (
    <SessionQuestionnaireDock
      clarification={clarification}
      countLabel={countLabel}
      // Digit keys stay with the focused session's own dock; the panel answers by pointer.
      enabled={false}
      onResolved={onResolved}
      // The asking session's Questions panel is not on screen here.
      panelAvailable={false}
      sessionId={ask.session_id}
      workspaceId={workspaceId}
    />
  );
}

/** The permission dock of the session that asked. */
function AttentionPermission({ ask, workspaceId, countLabel, onResolved }: AskControlProps) {
  const permission = usePendingPermission(ask, workspaceId);
  return (
    <PermissionDock
      countLabel={countLabel}
      // Digit keys stay with the focused session's own dock; the panel answers by pointer.
      enabled={false}
      onResolved={onResolved}
      permission={permission}
      sessionId={ask.session_id}
      workspaceId={workspaceId}
    />
  );
}

/**
 * The native control of one request. The answer goes to the session and request that asked, and a
 * failed answer keeps the ask with its cause while the controls stay live for a retry.
 */
export function AttentionAskControl({
  entry,
  countLabel,
  onResolved,
}: {
  entry: PanelAttentionAsk;
  countLabel: string | null;
  onResolved: () => void;
}) {
  const { ask, session } = entry;
  const workspaceId = session.workspace_id ?? "";
  if (ask.kind === "permission") {
    return (
      <AttentionPermission
        ask={ask}
        countLabel={countLabel}
        onResolved={onResolved}
        workspaceId={workspaceId}
      />
    );
  }
  if (isBrowserSignIn(ask)) {
    return (
      <AttentionSignIn
        ask={ask}
        countLabel={countLabel}
        onResolved={onResolved}
        session={session}
      />
    );
  }
  return (
    <AttentionQuestion
      agentName={session.agent_name}
      ask={ask}
      countLabel={countLabel}
      onResolved={onResolved}
      workspaceId={workspaceId}
    />
  );
}

/** One pending question or approval of a bound session, with its origin (ADR-007 decision 10). */
export function AttentionSessionAsk({
  entry,
  first,
  countLabel,
  onResolved,
}: {
  entry: PanelAttentionAsk;
  first: boolean;
  countLabel: string | null;
  onResolved: () => void;
}) {
  const { ask, session } = entry;
  const name = session.name?.trim() || session.agent_name;
  return (
    <div
      className="flex min-w-0 flex-col gap-1.5"
      data-kind={ask.kind}
      data-testid={`panel-attention-ask-${ask.interaction_id}`}
    >
      <AskOrigin first={first} name={name} session={session} since={ask.created_at} />
      <AttentionAskControl countLabel={countLabel} entry={entry} onResolved={onResolved} />
    </div>
  );
}
