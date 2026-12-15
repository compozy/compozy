import { useEffect } from "react";
import { useSelector } from "@xstate/store-react";

import { sessionRightRegionStore } from "@/systems/session-panels/right-region";

import { useSessionClarifications } from "../hooks/use-session-clarifications";
import { useSessionQuestionnaire } from "../hooks/use-session-questionnaire";
import { sessionQuestionnaireStore } from "../stores/session-questionnaire-store";
import type { ClarificationPending } from "../types";
import { SessionQuestionnaireDockView } from "./session-questionnaire-dock";
import { SessionQuestionnairePanelView } from "./session-questionnaire-panel";

export interface SessionQuestionnaireDockProps {
  clarification: ClarificationPending;
  sessionId: string;
  workspaceId: string;
  /** "1/N" when more decisions wait behind this one. */
  countLabel?: string | null;
  /** Document shortcuts listen only on the focused session's own dock. */
  enabled?: boolean;
  /** False where the session's Questions panel is not on screen, such as another session's panel. */
  panelAvailable?: boolean;
  onResolved?: () => void;
}

/** The composer dock of one pending clarification request. Hosts key it by request id. */
export function SessionQuestionnaireDock({
  clarification,
  sessionId,
  workspaceId,
  countLabel = null,
  enabled = true,
  panelAvailable = true,
  onResolved,
}: SessionQuestionnaireDockProps) {
  const model = useSessionQuestionnaire({
    clarification,
    sessionId,
    workspaceId,
    enabled,
    panelAvailable,
    onResolved,
  });
  return <SessionQuestionnaireDockView countLabel={countLabel} model={model} />;
}

/** Requests this client settled, before the pending read catches up. */
export function useSettledQuestionnaires(): Readonly<Record<string, true>> {
  return useSelector(sessionQuestionnaireStore, snapshot => snapshot.context.settled);
}

function QuestionnairePanelBody({
  clarification,
  sessionId,
  workspaceId,
  enabled,
}: {
  clarification: ClarificationPending;
  sessionId: string;
  workspaceId: string;
  enabled: boolean;
}) {
  const model = useSessionQuestionnaire({ clarification, sessionId, workspaceId, enabled });
  return <SessionQuestionnairePanelView model={model} />;
}

export interface SessionQuestionnairePanelProps {
  sessionId: string;
  workspaceId: string;
  enabled?: boolean;
}

/**
 * The session's Questions panel: the first pending questionnaire, the same one the composer dock
 * shows. The panel closes by itself once no questionnaire waits (answered, canceled elsewhere,
 * timed out).
 */
export function SessionQuestionnairePanel({
  sessionId,
  workspaceId,
  enabled = true,
}: SessionQuestionnairePanelProps) {
  const clarifications = useSessionClarifications(workspaceId, sessionId, { enabled });
  const settled = useSettledQuestionnaires();
  const pending = clarifications.data?.find(clarification => !settled[clarification.request_id]);
  const empty = clarifications.isSuccess && !pending;
  useEffect(() => {
    if (empty) sessionRightRegionStore.trigger.closed({ sessionId, kind: "questions" });
  }, [empty, sessionId]);
  if (!pending) return null;
  return (
    <QuestionnairePanelBody
      clarification={pending}
      enabled={enabled}
      key={pending.request_id}
      sessionId={sessionId}
      workspaceId={workspaceId}
    />
  );
}
