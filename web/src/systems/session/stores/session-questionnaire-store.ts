import { createStore } from "@xstate/store";

import type { QuestionnaireDraftAnswer } from "@/systems/session/lib/session-questionnaire";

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

interface SessionQuestionnaireContext {
  byRequest: Readonly<Record<string, QuestionnaireDraft>>;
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
 * that shows the request. Settling a request drops its draft.
 */
export const sessionQuestionnaireStore = createStore({
  context: { byRequest: {}, settled: {} } as SessionQuestionnaireContext,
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
    settled: (context, event: RequestEvent) => {
      const { [event.requestId]: _draft, ...byRequest } = context.byRequest;
      return { byRequest, settled: { ...context.settled, [event.requestId]: true as const } };
    },
    reset: () => ({ byRequest: {}, settled: {} }),
  },
});
