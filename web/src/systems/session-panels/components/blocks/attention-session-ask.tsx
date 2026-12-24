import * as m from "@compozy/i18n/messages/panels";
import { pendingInteractionPermission } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { AgentAvatar, Skeleton, Time } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";

// Deep imports: the session barrel reaches this system through the window, so a barrel edge
// here would close a cycle.
import { PermissionDock } from "@/systems/session/components/permission-dock";
import { SessionQuestionnaireDock } from "@/systems/session/components/session-questionnaire";
import { sessionClarificationsOptions } from "@/systems/session/lib/query-options";
import type { SessionPendingInteraction } from "@/systems/session/types";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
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

/** Who asks and how long the ask waits: relative time, because it waits for the operator. */
function AskOrigin({ name, since, first }: { name: string; since: string; first: boolean }) {
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-micro text-subtle">
      <AgentAvatar
        appearance={{ avatar: "generated", seed: name }}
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
function AttentionQuestion({ ask, workspaceId, countLabel, onResolved }: AskControlProps) {
  const computerId = useCurrentComputerId();
  const requestId = ask.provider_request_id;
  const { data } = useQuery({
    ...sessionClarificationsOptions(workspaceId, ask.session_id, true, computerId),
    refetchInterval: query =>
      query.state.data?.some(row => row.request_id === requestId)
        ? false
        : CLARIFICATION_CATCH_UP_MS,
  });
  const clarification = data?.find(row => row.request_id === requestId);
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
      <PermissionDock
        countLabel={countLabel}
        enabled={false}
        onResolved={onResolved}
        permission={pendingInteractionPermission(ask)}
        sessionId={ask.session_id}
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
  const locale = useLocale();

  const { inspectMember, canInspectActiveMember } = usePanelBlockHost();
  const { ask, session } = entry;
  const name = session.name?.trim() || session.agent_name;
  const origin = <AskOrigin first={first} name={name} since={ask.created_at} />;
  return (
    <div
      className="flex min-w-0 flex-col gap-1.5"
      data-kind={ask.kind}
      data-testid={`panel-attention-ask-${ask.interaction_id}`}
    >
      {inspectMember && ask.session_id === session.id && canInspectActiveMember?.(session.id) ? (
        <button
          type="button"
          aria-label={m.panels_inspect_name({ name }, { locale })}
          className="min-w-0 max-w-full self-start rounded-sm outline-none hover:underline focus-visible:shadow-focus-ring"
          onClick={event => inspectMember(session.id, event.currentTarget)}
        >
          {origin}
        </button>
      ) : (
        origin
      )}
      <AttentionAskControl countLabel={countLabel} entry={entry} onResolved={onResolved} />
    </div>
  );
}
