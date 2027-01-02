import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import {
  ArrowRight,
  ChevronLeft,
  ChevronRight,
  MessageCircleQuestion,
  PauseCircle,
} from "@compozy/ui/icons";

import { Button, ConfirmDialog, Dock, cn } from "@compozy/ui";

import type { SessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";

interface ModelProps {
  model: SessionQuestionnaireModel;
}

/** Whether the agent waits for these answers, keeps working meanwhile, or went on without them. */
export function QuestionnaireRequestStatus({ model }: ModelProps) {
  const locale = useLocale();

  const waiting = model.mode === "blocking" && !model.closed;
  const Icon = waiting ? PauseCircle : MessageCircleQuestion;
  const label = model.closed
    ? m.composer_not_sent({}, { locale })
    : waiting
      ? m.composer_waiting_for_you({}, { locale })
      : m.composer_optional({}, { locale });
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 text-meta font-medium",
        waiting ? "text-attn" : "text-muted-foreground"
      )}
      data-mode={model.mode}
      data-testid="clarification-dock-mode"
    >
      <Icon aria-hidden="true" className="size-4" />
      {label}
    </span>
  );
}

/** Says that the question is from before a restart, so an old request does not look new. */
export function QuestionnaireOrigin({ model }: ModelProps) {
  const locale = useLocale();

  if (!model.questionnaire.askedBeforeRestart) return null;
  return (
    <p className="text-meta text-subtle" data-testid="clarification-dock-origin">
      {m.composer_asked_before_a_restart({}, { locale })}
    </p>
  );
}

/** One segment per question: answered, unanswered or current. A segment opens its question. */
export function QuestionnaireSteps({ model }: ModelProps) {
  const locale = useLocale();

  if (model.total === 1) return null;
  return (
    <nav aria-label={m.composer_questions({}, { locale })} className="flex min-w-0 flex-1 gap-1">
      {model.questionnaire.questions.map((question, i) => {
        const active = i === model.index && (model.view !== "panel" || model.expanded);
        const filled = Boolean(model.values[i]);
        const label = `${i + 1}. ${question.title} · ${filled ? m.composer_answered_2({}, { locale }) : m.composer_unanswered({}, { locale })}`;
        return (
          <Button
            key={question.key}
            aria-current={active ? "step" : undefined}
            aria-label={label}
            className="group/step h-5 min-w-0 flex-1 rounded-xs border-0 p-0 hover:bg-transparent"
            data-answered={filled}
            data-testid="clarification-dock-step"
            onClick={() => model.goTo(i)}
            title={label}
            variant="ghost"
          >
            <span
              className={cn(
                "h-1 w-full rounded-pill transition-colors group-hover/step:bg-muted-foreground",
                filled ? "bg-success" : "bg-line-strong",
                active && "bg-fg"
              )}
            />
          </Button>
        );
      })}
    </nav>
  );
}

/** Drops the answers that the agent never got. It takes no focus, so a held Enter keeps them. */
export function QuestionnaireDismiss({ model }: ModelProps) {
  const locale = useLocale();

  if (!model.dismiss) return null;
  return (
    <Button
      className="ml-auto shrink-0"
      data-testid="clarification-dock-dismiss"
      onClick={model.dismiss}
      size="sm"
      variant="ghost"
    >
      {m.composer_dismiss({}, { locale })}
    </Button>
  );
}

/** Cancel, Back and the primary action: Next, Next unanswered or the explicit send. */
export function QuestionnaireActions({ model }: ModelProps) {
  const locale = useLocale();

  const { action, advance, canAdvance, showSend, goTo, index, total, view } = model;
  if (model.closed) {
    return (
      <Dock.Actions className="shrink-0">
        <QuestionnaireDismiss model={model} />
      </Dock.Actions>
    );
  }
  return (
    <Dock.Actions className="shrink-0 flex-wrap gap-1.5">
      <Button
        className="-ms-3.25 me-auto"
        data-testid="clarification-dock-cancel"
        disabled={model.submitting}
        onClick={model.requestCancel}
        variant="quiet"
      >
        {m.composer_cancel({}, { locale })}
      </Button>
      {view === "card" && total > 1 && index > 0 ? (
        <Button
          aria-label={m.composer_back({}, { locale })}
          className="px-1 @xs:px-3"
          data-testid="clarification-dock-back"
          onClick={() => goTo(index - 1)}
          variant="ghost"
        >
          <ChevronLeft aria-hidden="true" className="size-3.5" />{" "}
          <span className="hidden @xs:inline">{m.composer_back({}, { locale })}</span>
        </Button>
      ) : null}
      <Button
        className="@max-3xs:ml-auto"
        data-testid="clarification-dock-submit"
        disabled={!canAdvance}
        onClick={advance}
        variant="primary"
      >
        {action}
        {showSend ? (
          <ArrowRight aria-hidden="true" className="size-3.5" />
        ) : (
          <ChevronRight aria-hidden="true" className="size-3.5" />
        )}
      </Button>
    </Dock.Actions>
  );
}

/** Sending, canceling and a retryable failure, as quiet status lines. */
export function QuestionnaireStatus({ model }: ModelProps) {
  const locale = useLocale();

  return (
    <>
      {model.submittingKind ? (
        <Dock.Status data-testid="clarification-dock-status" role="status">
          {model.submittingKind === "cancel"
            ? m.composer_canceling({}, { locale })
            : model.total === 1
              ? m.composer_sending_your_answer({}, { locale })
              : m.composer_sending_your_answers({}, { locale })}
        </Dock.Status>
      ) : null}
      {model.errorMessage ? (
        <Dock.Status data-testid="clarification-dock-error" role="alert" tone="destructive">
          {model.errorMessage}
        </Dock.Status>
      ) : null}
    </>
  );
}

/** Confirms discarding draft answers. Nothing is sent; the agent learns only that you canceled. */
export function QuestionnaireCancelDialog({ model }: ModelProps) {
  const locale = useLocale();

  const single = model.total === 1;
  const drafts =
    model.count === 1
      ? m.composer_draft_answer({}, { locale })
      : m.composer_count_draft_answers({ count: model.count }, { locale });
  const effect =
    model.mode === "blocking"
      ? m.composer_the_agent_continues_without_your_answers({}, { locale })
      : m.composer_the_agent_keeps_working({}, { locale });
  return (
    <ConfirmDialog
      cancelLabel={m.composer_keep_answering({}, { locale })}
      confirmLabel={
        single
          ? m.composer_cancel_question({}, { locale })
          : m.composer_cancel_questions({}, { locale })
      }
      description={m.composer_your_drafts_will_be_discarded_effect({ drafts, effect }, { locale })}
      onConfirm={model.cancel}
      onOpenChange={model.setConfirming}
      open={model.confirming}
      title={
        single
          ? m.composer_cancel_this_question({}, { locale })
          : m.composer_cancel_all_questions({}, { locale })
      }
      tone="destructive"
    />
  );
}
