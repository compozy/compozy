import { useGoalReplacementQuestion } from "../../hooks/use-goal-replacement";
import { SessionGoalCommandErrorNotice } from "./session-goal-command-error-notice";
import { SessionGoalReplaceQuestion } from "./session-goal-replace-question";

/** What the last `/goal` command left: a question that the person can answer, or its refusal. */
export function SessionGoalCommandFeedback({
  workspaceId,
  sessionId,
}: {
  workspaceId: string;
  sessionId: string;
}) {
  const question = useGoalReplacementQuestion(workspaceId, sessionId);
  if (!question) return <SessionGoalCommandErrorNotice sessionId={sessionId} />;
  return (
    <SessionGoalReplaceQuestion
      // Another open Goal is another question, with its own request ID.
      key={`${question.open.run_id}:${question.objective}`}
      question={question}
      sessionId={sessionId}
      workspaceId={workspaceId}
    />
  );
}
