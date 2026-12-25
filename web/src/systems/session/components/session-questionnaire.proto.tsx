import type { ClarifyEventView } from "@compozy/client-core";
import { useState } from "react";

import { Eyebrow, PageContent } from "@compozy/ui";

import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { useSessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";
import { questionnaireFromPending } from "@/systems/session/lib/session-questionnaire";
import {
  exportGuidePending,
  exportNoteAnsweredEvent,
  exportNotePending,
  exportSpecAnsweredEvent,
  exportSpecCanceledEvent,
  exportSpecPending,
  questionnaireEventFixture,
  releasePathTimedOutEvent,
} from "@/systems/session/mocks/session-questionnaire-fixtures";
import {
  EMPTY_QUESTIONNAIRE_DRAFT,
  sessionQuestionnaireStore,
} from "@/systems/session/stores/session-questionnaire-store";
import type { ClarificationPending } from "@/systems/session/types";
import { ClarificationReceipt } from "@/systems/session/components/clarification-receipt";
import { SessionQuestionnaireDockView } from "@/systems/session/components/session-questionnaire-dock";
import { SessionQuestionnairePanelView } from "@/systems/session/components/session-questionnaire-panel";

export const meta = definePrototype({
  title: "Session questions",
  route: "/sessions/$id",
  surface: "Questions above the composer and in the right panel",
  states: [
    { id: "waiting", label: "Waiting for you · 10 questions" },
    { id: "optional", label: "Agent keeps working · 2 questions" },
    { id: "panel", label: "All questions · 2 answered" },
    { id: "single", label: "One written answer" },
    { id: "collapsed", label: "Collapsed · draft saved" },
    { id: "last", label: "Last question · 9 answered" },
    { id: "answered-elsewhere", label: "Not sent · another answer came first" },
    { id: "sent", label: "Answers sent · work resumes" },
    { id: "canceled", label: "Canceled · no answers sent" },
  ],
});

interface Scene {
  pending: ClarificationPending;
  /** Questions answered with their first choice before the scene opens. */
  answered: number;
  panel: boolean;
  collapsed: boolean;
  /** Why the question settled without these answers. */
  closed?: string;
}

const scenes: Record<string, Scene> = {
  waiting: { pending: exportSpecPending, answered: 0, panel: false, collapsed: false },
  optional: { pending: exportGuidePending, answered: 0, panel: false, collapsed: false },
  panel: { pending: exportSpecPending, answered: 2, panel: true, collapsed: false },
  single: { pending: exportNotePending, answered: 0, panel: false, collapsed: false },
  collapsed: { pending: exportSpecPending, answered: 2, panel: false, collapsed: true },
  last: { pending: exportSpecPending, answered: 9, panel: false, collapsed: false },
  "answered-elsewhere": {
    pending: exportSpecPending,
    answered: 10,
    panel: false,
    collapsed: false,
    closed: "Another answer reached the agent first. Yours stays here until you dismiss it.",
  },
};

function seed(requestId: string, scene: Scene) {
  const questions = questionnaireFromPending(scene.pending).questions;
  const answers = Object.fromEntries(
    questions.slice(0, scene.answered).map(question => [question.key, { choice: 0, text: "" }])
  );
  sessionQuestionnaireStore.trigger.seeded({
    requestId,
    draft: {
      ...EMPTY_QUESTIONNAIRE_DRAFT,
      answers,
      index: Math.min(scene.answered, questions.length - 1),
      collapsed: scene.collapsed,
    },
  });
}

/** The real dock and panel views over a local draft; sending or canceling shows the receipt. */
function QuestionnaireScene({ state, scene }: { state: string; scene: Scene }) {
  const requestId = `${scene.pending.request_id}-${state}`;
  const [panelOpen, setPanelOpen] = useState(() => {
    seed(requestId, scene);
    return scene.panel;
  });
  const [outcome, setOutcome] = useState<ClarifyEventView | null>(null);
  const model = useSessionQuestionnaireModel({
    questionnaire: questionnaireFromPending({ ...scene.pending, request_id: requestId }),
    shortcuts: outcome === null,
    panelOpen,
    onOpenPanel: () => setPanelOpen(true),
    onClosePanel: () => setPanelOpen(false),
    onSubmit: body => {
      setPanelOpen(false);
      const answers = (body.answers ?? [body]).map(item => ({
        choice: item.choice_index ?? null,
        choice_indices: item.choice_indices ?? [],
        text: item.text ?? "",
      }));
      setOutcome(questionnaireEventFixture("resolved", scene.pending, answers));
    },
    onCancel: () => {
      setPanelOpen(false);
      setOutcome(questionnaireEventFixture("canceled", scene.pending, null));
    },
    onDismiss: scene.closed ? () => setOutcome(exportSpecAnsweredEvent) : null,
    submitting: false,
    submittingKind: null,
    errorMessage: scene.closed ?? null,
  });

  if (outcome) {
    return (
      <PageContent className="flex max-w-3xl flex-col gap-3" density="compact">
        <ClarificationReceipt view={outcome} />
      </PageContent>
    );
  }
  if (panelOpen) {
    return (
      <PageContent className="flex h-[720px] max-w-md flex-col" density="compact">
        <SessionQuestionnairePanelView model={model} />
      </PageContent>
    );
  }
  return (
    <PageContent className="flex max-w-3xl flex-col gap-3" density="compact">
      <SessionQuestionnaireDockView model={model} />
    </PageContent>
  );
}

export default function SessionQuestionnairePrototype({ state }: PrototypeProps) {
  if (state === "sent") {
    return (
      <PageContent className="flex max-w-3xl flex-col gap-3" density="compact">
        <Eyebrow>Ten answers</Eyebrow>
        <ClarificationReceipt view={exportSpecAnsweredEvent} />
        <Eyebrow>One written answer</Eyebrow>
        <ClarificationReceipt view={exportNoteAnsweredEvent} />
      </PageContent>
    );
  }
  if (state === "canceled") {
    return (
      <PageContent className="flex max-w-3xl flex-col gap-3" density="compact">
        <ClarificationReceipt view={exportSpecCanceledEvent} />
        <Eyebrow>Timed out</Eyebrow>
        <ClarificationReceipt view={releasePathTimedOutEvent} />
      </PageContent>
    );
  }
  const scene = scenes[state] ?? scenes.waiting!;
  return <QuestionnaireScene key={state} scene={scene} state={state} />;
}
