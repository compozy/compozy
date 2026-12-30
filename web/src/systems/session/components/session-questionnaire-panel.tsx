import * as m from "@compozy/i18n/messages/composer";
import * as transcriptMessages from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { useLayoutEffect, useRef } from "react";
import { Check, ChevronRight } from "@compozy/ui/icons";

import { Button, cn } from "@compozy/ui";

import { SessionPanelFrame } from "@/systems/session-panels/panel-frame";

import type { SessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";
import {
  QuestionnaireActions,
  QuestionnaireCancelDialog,
  QuestionnaireRequestStatus,
  QuestionnaireStatus,
  QuestionnaireSteps,
} from "@/systems/session/components/session-questionnaire-parts";
import { QuestionnaireQuestion } from "@/systems/session/components/session-questionnaire-question";
import { useQuestionnaireTalk } from "@/systems/session/components/session-questionnaire-talk";

export interface SessionQuestionnairePanelViewProps {
  model: SessionQuestionnaireModel;
}

/**
 * Every question of the pending questionnaire in the session's right region. Rows show each
 * answer; the open row edits it with the same drafts as the composer dock. On short viewports a
 * long questionnaire opens on the overview with every row closed.
 */
export function SessionQuestionnairePanelView({ model }: SessionQuestionnairePanelViewProps) {
  const locale = useLocale();
  const talk = useQuestionnaireTalk(model.questionnaire.requestId);

  const active = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (!model.shortcuts) return;
    const item = active.current;
    if (!item || item.contains(document.activeElement)) return;
    item.scrollIntoView({ block: "nearest" });
    item.querySelector("button")?.focus({ preventScroll: true });
  }, [model.index, model.expanded, model.shortcuts]);

  return (
    <SessionPanelFrame
      className="border-l border-line-soft"
      footer={
        <div className="flex flex-col gap-1.5 px-4 py-3">
          <QuestionnaireActions model={model} />
          <QuestionnaireStatus model={model} />
        </div>
      }
      header={
        <div className="flex items-center gap-4 px-4 py-2.5">
          <QuestionnaireRequestStatus model={model} />
          <QuestionnaireSteps model={model} />
          {talk ? (
            <Button
              className="ms-auto shrink-0"
              data-testid="clarification-see-the-talk"
              onClick={talk.open}
              size="sm"
              variant="quiet"
            >
              {transcriptMessages.transcript_messages_agent_see_the_talk({}, { locale })}
            </Button>
          ) : null}
        </div>
      }
      icon="list-checks"
      onClose={model.closePanel}
      title={m.composer_questions({}, { locale })}
      titleAccessory={
        <span
          className="text-meta text-subtle tabular-nums"
          data-testid="session-questions-panel-progress"
          role="status"
        >
          {model.count} {m.composer_of({}, { locale })} {model.total}{" "}
          {m.composer_answered({}, { locale })}
        </span>
      }
    >
      <div
        className="divide-y divide-line px-4 py-1"
        data-questionnaire=""
        data-testid="session-questions-panel"
      >
        {model.questionnaire.questions.map((question, i) => {
          const open = i === model.index && model.expanded;
          const value = model.values[i];
          return (
            <div
              className="scroll-my-2"
              data-answered={Boolean(value)}
              data-testid="session-questions-panel-row"
              key={question.key}
              ref={open ? active : undefined}
            >
              <Button
                aria-current={open ? "step" : undefined}
                aria-expanded={open}
                className="h-auto min-h-9 w-full items-start justify-start gap-2.5 rounded-md border-0 px-1 py-2 text-left font-normal whitespace-normal aria-expanded:bg-transparent [@media(max-height:879px)]:min-h-8 [@media(max-height:879px)]:py-1.5"
                onClick={() => (open ? model.collapseRow() : model.goTo(i))}
                variant="ghost"
              >
                <span
                  className={cn(
                    "grid size-5 shrink-0 place-items-center rounded-pill text-eyebrow tabular-nums",
                    value ? "bg-success-tint text-success" : "bg-surface-2 text-muted-foreground",
                    open && "bg-fg text-canvas"
                  )}
                >
                  {value && !open ? (
                    <Check aria-label={m.composer_answered_2({}, { locale })} className="size-3" />
                  ) : (
                    i + 1
                  )}
                </span>
                <span className="min-w-0 flex-1">
                  <span
                    className={cn(
                      "block text-body wrap-anywhere whitespace-pre-line",
                      open && "font-semibold text-fg-strong"
                    )}
                  >
                    {question.title}
                  </span>
                  {!open && value ? (
                    <span className="mt-0.5 block truncate text-meta text-muted-foreground">
                      {value}
                    </span>
                  ) : null}
                </span>
                <ChevronRight
                  aria-hidden="true"
                  className={cn("mt-0.5 size-3.5 text-subtle", open && "rotate-90")}
                />
              </Button>
              {open ? (
                <div className="pr-1 pb-3 pl-8.5">
                  <QuestionnaireQuestion model={model} />
                </div>
              ) : null}
            </div>
          );
        })}
      </div>
      <QuestionnaireCancelDialog model={model} />
    </SessionPanelFrame>
  );
}
