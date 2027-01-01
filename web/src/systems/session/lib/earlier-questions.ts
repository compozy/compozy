import { isEarlierQuestion } from "@compozy/client-core";

import type { ClarificationPending, SessionPayload, SessionPendingInteraction } from "../types";
import { BROWSER_SIGN_IN_TOOL } from "./session-asks";

/** The stored record of a question, in the shape that the question dock reads. */
export function questionFromInteraction(
  interaction: SessionPendingInteraction,
  agentName: string
): ClarificationPending {
  return {
    agent_name: agentName,
    session_id: interaction.session_id,
    request_id: interaction.provider_request_id,
    asked_at: interaction.created_at,
    deadline: interaction.expires_at ?? null,
    mode: interaction.mode,
    question: interaction.title ?? "",
    description: interaction.description,
    choices: interaction.choices,
    choices_only: interaction.choices_only ?? false,
    choice_descriptions: interaction.choice_descriptions,
    multiple: interaction.multiple ?? false,
    recommended: interaction.recommended,
    questions: interaction.questions,
    truncated_choices: 0,
    askedBeforeRestart: true,
  };
}

function earlierInteractions(
  session: Pick<SessionPayload, "pending_interactions">
): SessionPendingInteraction[] {
  // Only the Browser can answer a sign-in.
  return (session.pending_interactions ?? []).filter(
    interaction => isEarlierQuestion(interaction) && interaction.tool_id !== BROWSER_SIGN_IN_TOOL
  );
}

/**
 * The questions from before a restart that still wait for an answer. The live question read does
 * not have them, because the turn that asked is gone.
 */
export function earlierQuestions(
  session: Pick<SessionPayload, "agent_name" | "pending_interactions">
): ClarificationPending[] {
  return earlierInteractions(session).map(interaction =>
    questionFromInteraction(interaction, session.agent_name)
  );
}

/** The interrupted turn that waits for an answer, or undefined. */
export function earlierQuestionTurn(
  session: Pick<SessionPayload, "pending_interactions">
): string | undefined {
  return earlierInteractions(session).find(interaction => interaction.turn_id)?.turn_id;
}
