import { use, useEffect } from "react";

import { sessionRightRegionStore } from "@/systems/session-panels/right-region";

import { useEarlierQuestions } from "@/systems/session/hooks/use-earlier-questions";
import { useSessionClarifications } from "@/systems/session/hooks/use-session-clarifications";
import {
  useSessionQuestionnaire,
  useSessionQuestionnaireQueue,
} from "@/systems/session/hooks/use-session-questionnaire";
import { SessionQuestionsPanelContext } from "@/systems/session/lib/session-questions-panel-context";
import type { ClarificationPending } from "@/systems/session/types";
import { SessionQuestionnaireDockView } from "@/systems/session/components/session-questionnaire-dock";
import { SessionQuestionnairePanelView } from "@/systems/session/components/session-questionnaire-panel";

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
  const questionsPanel = use(SessionQuestionsPanelContext);
  const model = useSessionQuestionnaire({
    clarification,
    sessionId,
    workspaceId,
    enabled,
    panelAvailable: panelAvailable && questionsPanel,
    onResolved,
  });
  return <SessionQuestionnaireDockView countLabel={countLabel} model={model} />;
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
 * The session's Questions panel: the first questionnaire of the queue, the same one the composer
 * dock shows. The panel closes by itself once none remains (answered, canceled elsewhere, timed
 * out, dismissed).
 */
export function SessionQuestionnairePanel({
  sessionId,
  workspaceId,
  enabled = true,
}: SessionQuestionnairePanelProps) {
  const clarifications = useSessionClarifications(workspaceId, sessionId);
  const [pending] = useSessionQuestionnaireQueue(
    sessionId,
    clarifications.data ?? [],
    useEarlierQuestions(workspaceId, sessionId)
  );
  // A failed refresh retains the last authoritative list. Local settlement can exhaust it.
  const empty = !pending && (clarifications.isSuccess || Boolean(clarifications.data?.length));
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
