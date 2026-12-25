import { createStore } from "@xstate/store";

import type { ClarificationClosure } from "@/systems/session/lib/clarification-outcome";
import type { QuestionnaireDraftAnswer } from "@/systems/session/lib/session-questionnaire";
import type { ClarificationPending } from "@/systems/session/types";

/**
 * The operator's local work on one pending questionnaire. Answers stay here until an explicit
 * send, and the composer dock and the Questions panel edit the same value.
 */
export interface QuestionnaireDraft {
  /** Draft answers keyed by question key. */
  answers: Readonly<Record<string, QuestionnaireDraftAnswer>>;
  /** The question on screen. */
  index: number;
  /** The last move went forward, for the slide direction. */
  forward: boolean;
  /** The panel shows the current question open; false shows the overview of every question. */
  expanded: boolean;
  /** The dock shows one summary line instead of the question. */
  collapsed: boolean;
  /** The cancel confirmation is open. */
  confirming: boolean;
}

export const EMPTY_QUESTIONNAIRE_DRAFT: QuestionnaireDraft = {
  answers: {},
  index: 0,
  forward: true,
  expanded: true,
  collapsed: false,
  confirming: false,
};

/** A question that settled before the operator's answer landed. The draft stays until dismissed. */
export interface ClosedQuestionnaire {
  sessionId: string;
  clarification: ClarificationPending;
  closure: ClarificationClosure;
}

interface SessionQuestionnaireContext {
  byRequest: Readonly<Record<string, QuestionnaireDraft>>;
  /** Requests that took another answer or none, kept on screen with the operator's own answers. */
  closed: Readonly<Record<string, ClosedQuestionnaire>>;
  /** Requests settled from this client, hidden before the pending read catches up. */
  settled: Readonly<Record<string, true>>;
}

function withDraft(
  context: SessionQuestionnaireContext,
  requestId: string,
  update: (draft: QuestionnaireDraft) => QuestionnaireDraft
): SessionQuestionnaireContext {
  if (!requestId) return context;
  const current = context.byRequest[requestId] ?? EMPTY_QUESTIONNAIRE_DRAFT;
  const next = update(current);
  if (next === current) return context;
  return { ...context, byRequest: { ...context.byRequest, [requestId]: next } };
}

type RequestEvent = { requestId: string };

/**
 * Transient, never persisted: one draft per pending clarification request, shared by every surface
 * that shows the request. Settling a request drops its draft. A closed request keeps it: the agent
 * never got those answers, so only the operator drops them.
 */
export const sessionQuestionnaireStore = createStore({
  context: { byRequest: {}, closed: {}, settled: {} } as SessionQuestionnaireContext,
  on: {
    seeded: (context, event: RequestEvent & { draft: QuestionnaireDraft }) =>
      context.byRequest[event.requestId]
        ? context
        : withDraft(context, event.requestId, () => event.draft),
    answered: (context, event: RequestEvent & { key: string; answer: QuestionnaireDraftAnswer }) =>
      withDraft(context, event.requestId, draft => ({
        ...draft,
        answers: { ...draft.answers, [event.key]: event.answer },
      })),
    // The note of a multiple question travels beside its marked set, so the
    // note's own update merges with the marks the draft already carries. The
    // merge reads the draft's own state, so a fast typist never loses a
    // character to a stale closure.
    noted: (context, event: RequestEvent & { key: string; text: string }) =>
      withDraft(context, event.requestId, draft => {
        const answer = draft.answers[event.key] ?? { text: "" };
        return {
          ...draft,
          answers: { ...draft.answers, [event.key]: { ...answer, text: event.text } },
        };
      }),
    // Marking a choice keeps the note the draft already carries, for the same
    // reason: the merge reads the draft's own state.
    marked: (context, event: RequestEvent & { key: string; choice: number; marked: boolean }) =>
      withDraft(context, event.requestId, draft => {
        const answer = draft.answers[event.key] ?? { text: "" };
        const marked = answer.choices ?? [];
        const choices = event.marked
          ? [...marked, event.choice]
          : marked.filter(index => index !== event.choice);
        return {
          ...draft,
          answers: { ...draft.answers, [event.key]: { ...answer, choices } },
        };
      }),
    moved: (context, event: RequestEvent & { index: number }) =>
      withDraft(context, event.requestId, draft => ({
        ...draft,
        index: event.index,
        forward: event.index > draft.index,
        expanded: true,
      })),
    rowCollapsed: (context, event: RequestEvent) =>
      withDraft(context, event.requestId, draft =>
        draft.expanded ? { ...draft, expanded: false } : draft
      ),
    panelOpened: (context, event: RequestEvent & { overview: boolean }) =>
      withDraft(context, event.requestId, draft => ({ ...draft, expanded: !event.overview })),
    collapsedChanged: (context, event: RequestEvent & { collapsed: boolean }) =>
      withDraft(context, event.requestId, draft =>
        draft.collapsed === event.collapsed ? draft : { ...draft, collapsed: event.collapsed }
      ),
    confirmingChanged: (context, event: RequestEvent & { confirming: boolean }) =>
      withDraft(context, event.requestId, draft =>
        draft.confirming === event.confirming ? draft : { ...draft, confirming: event.confirming }
      ),
    closed: (context, event: RequestEvent & ClosedQuestionnaire) => ({
      ...context,
      closed: {
        ...context.closed,
        [event.requestId]: {
          sessionId: event.sessionId,
          clarification: event.clarification,
          closure: event.closure,
        },
      },
    }),
    settled: (context, event: RequestEvent) => {
      const { [event.requestId]: _draft, ...byRequest } = context.byRequest;
      const { [event.requestId]: _closed, ...closed } = context.closed;
      return {
        byRequest,
        closed,
        settled: { ...context.settled, [event.requestId]: true as const },
      };
    },
    reset: () => ({ byRequest: {}, closed: {}, settled: {} }),
  },
});
