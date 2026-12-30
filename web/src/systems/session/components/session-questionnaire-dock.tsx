import * as m from "@compozy/i18n/messages/composer";
import * as transcriptMessages from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown, ChevronUp, PanelRight } from "@compozy/ui/icons";

import { Button, Dock, cn } from "@compozy/ui";

import type { SessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";
import {
  QuestionnaireActions,
  QuestionnaireCancelDialog,
  QuestionnaireDismiss,
  QuestionnaireRequestStatus,
  QuestionnaireStatus,
  QuestionnaireSteps,
} from "@/systems/session/components/session-questionnaire-parts";
import { QuestionnaireQuestion } from "@/systems/session/components/session-questionnaire-question";
import {
  useQuestionnaireTalk,
  type QuestionnaireTalkAction,
} from "@/systems/session/components/session-questionnaire-talk";

export interface SessionQuestionnaireDockViewProps {
  model: SessionQuestionnaireModel;
  /** "1/N" when more decisions wait behind this one. */
  countLabel?: string | null;
}

/** First non-blank line: the collapsed dock's one-line summary of a single question. */
function firstLine(text: string): string {
  return text.split("\n").find(line => line.trim().length > 0) ?? text;
}

function CollapsedDock({
  model,
  countLabel,
  talk,
}: SessionQuestionnaireDockViewProps & { talk: QuestionnaireTalkAction | null }) {
  const locale = useLocale();

  const { current, total } = model;
  return (
    <Dock
      aria-label={m.composer_questions({}, { locale })}
      className="@container flex-row flex-wrap items-center gap-2 px-3 py-2"
      data-expanded="false"
      data-questionnaire=""
      data-testid="clarification-dock"
      role="region"
    >
      <QuestionnaireRequestStatus model={model} />
      <span
        className="min-w-0 flex-1 truncate text-meta text-muted-foreground"
        data-testid="clarification-dock-summary"
      >
        {total > 1 ? (
          <>
            <span aria-hidden="true" className="@sm:hidden">
              {model.count}/{total}
            </span>
            <span className="sr-only @sm:not-sr-only">
              {model.count} {m.composer_of({}, { locale })} {total}{" "}
              {m.composer_answered({}, { locale })}
            </span>
          </>
        ) : (
          firstLine(current.title)
        )}
      </span>
      {countLabel ? (
        <Dock.Count data-testid="clarification-dock-count">{countLabel}</Dock.Count>
      ) : null}
      {talk ? (
        <Button
          className="shrink-0"
          data-testid="clarification-see-the-talk"
          onClick={talk.open}
          size="sm"
          variant="quiet"
        >
          {transcriptMessages.transcript_messages_agent_see_the_talk({}, { locale })}
        </Button>
      ) : null}
      {model.closed ? (
        <QuestionnaireDismiss model={model} />
      ) : (
        <Button
          data-testid="clarification-dock-cancel"
          disabled={model.submitting}
          onClick={model.requestCancel}
          size="sm"
          variant="quiet"
        >
          {m.composer_cancel({}, { locale })}
        </Button>
      )}
      <Button
        aria-expanded={false}
        data-testid="clarification-dock-toggle"
        onClick={() => model.setCollapsed(false)}
        size="sm"
        variant="ghost"
      >
        {m.composer_show({}, { locale })}
        <ChevronUp aria-hidden="true" />
      </Button>
    </Dock>
  );
}

function QuestionnaireDockHeader({
  model,
  countLabel,
  talk,
}: SessionQuestionnaireDockViewProps & { talk: QuestionnaireTalkAction | null }) {
  const locale = useLocale();

  const { index, total } = model;
  return (
    <div className="shrink-0 px-2 pt-2 @xs:px-4 @xs:pt-3">
      <Dock.Head className="flex-wrap gap-x-1 gap-y-0 @xs:flex-nowrap @xs:gap-2">
        <QuestionnaireRequestStatus model={model} />
        {total > 1 ? (
          <Dock.Count
            className="shrink-0 text-meta whitespace-nowrap text-muted-foreground @xs:border-l @xs:border-line-strong @xs:pl-2"
            data-testid="clarification-dock-progress"
          >
            {index + 1} {m.composer_of({}, { locale })} {total}
          </Dock.Count>
        ) : null}
        {countLabel ? (
          <Dock.Count data-testid="clarification-dock-count">{countLabel}</Dock.Count>
        ) : null}
        {model.deadlineHint ? (
          <Dock.Deadline
            className="ms-auto hidden text-meta text-subtle @md:inline"
            data-testid="clarification-dock-deadline"
          >
            {m.composer_times_out({}, { locale })} {model.deadlineHint}
          </Dock.Deadline>
        ) : null}
        {talk ? (
          <Button
            className={cn("ms-auto shrink-0", model.deadlineHint && "@md:ms-0")}
            data-testid="clarification-see-the-talk"
            onClick={talk.open}
            size="sm"
            variant="quiet"
          >
            {transcriptMessages.transcript_messages_agent_see_the_talk({}, { locale })}
          </Button>
        ) : null}
        {model.canOpenPanel ? (
          <Button
            aria-label={
              total > 1
                ? m.composer_view_all_questions_in_side_panel({}, { locale })
                : m.composer_open_question_in_side_panel({}, { locale })
            }
            className={cn(
              !talk && "ms-auto",
              !talk && model.deadlineHint && "@md:ms-0",
              "shrink-0"
            )}
            data-testid="clarification-dock-open-panel"
            onClick={model.openPanel}
            size="sm"
            variant="quiet"
          >
            <PanelRight aria-hidden="true" />
            <span className="hidden @xs:inline">
              {total > 1
                ? m.composer_view_all({}, { locale })
                : m.composer_open_in_panel({}, { locale })}
            </span>
          </Button>
        ) : null}
        <Button
          aria-expanded
          aria-label={m.composer_collapse_questions({}, { locale })}
          className={cn(
            !talk && !model.canOpenPanel && "ms-auto",
            !talk && !model.canOpenPanel && model.deadlineHint && "@md:ms-0"
          )}
          data-testid="clarification-dock-toggle"
          onClick={() => model.setCollapsed(true)}
          size="icon-sm"
          variant="quiet"
        >
          <ChevronDown aria-hidden="true" />
        </Button>
      </Dock.Head>
      <QuestionnaireSteps model={model} />
    </div>
  );
}

/**
 * The pending questionnaire above the composer: status, progress, one question at a time, and an
 * explicit send. It collapses to one line and hands off to the Questions panel in one click. The
 * panel and the dock edit the same drafts, so the dock hides while the panel is open.
 */
export function SessionQuestionnaireDockView({
  model,
  countLabel = null,
}: SessionQuestionnaireDockViewProps) {
  const locale = useLocale();
  const talk = useQuestionnaireTalk(model.questionnaire.requestId);

  const { current, forward, index, total, view } = model;
  if (view === "panel") return null;
  return (
    <>
      {view === "collapsed" ? (
        <CollapsedDock countLabel={countLabel} model={model} talk={talk} />
      ) : (
        <Dock
          aria-label={m.composer_questions({}, { locale })}
          className="@container max-h-[min(60dvh,32rem)] min-h-0 gap-0 overflow-y-auto p-0"
          data-expanded="true"
          data-mode={model.mode}
          data-questionnaire=""
          data-testid="clarification-dock"
          role="region"
        >
          <QuestionnaireDockHeader countLabel={countLabel} model={model} talk={talk} />
          <div
            className="min-h-18 flex-1 overflow-x-hidden overflow-y-auto px-2 pt-2 pb-3 @xs:px-4"
            key={current.key}
          >
            <div
              className={cn(
                "animate-in duration-base fade-in motion-reduce:animate-none",
                forward ? "slide-in-from-right-2" : "slide-in-from-left-2"
              )}
            >
              <QuestionnaireQuestion model={model} />
            </div>
          </div>
          <div className="flex shrink-0 flex-col gap-1.5 border-t border-line px-2 py-2.5 @xs:px-4">
            <QuestionnaireActions model={model} />
            <QuestionnaireStatus model={model} />
          </div>
          <span aria-live="polite" className="sr-only">
            {total > 1
              ? m.composer_value_of_total_title(
                  { value: index + 1, total, title: current.title },
                  { locale }
                )
              : current.title}
          </span>
        </Dock>
      )}
      <QuestionnaireCancelDialog model={model} />
    </>
  );
}
