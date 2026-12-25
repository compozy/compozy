import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { type Ref, useRef } from "react";
import { Check, PenLine } from "@compozy/ui/icons";

import {
  Button,
  ChoiceFree,
  ChoiceFreeTextarea,
  ChoiceKey,
  ChoiceList,
  ChoiceRow,
  isImeKey,
  Pill,
  cn,
  hasKeyModifier,
} from "@compozy/ui";

import {
  useQuestionnaireDescriptionIds,
  useQuestionnaireDraft,
  useQuestionnaireShortcuts,
} from "@/systems/session/hooks/use-questionnaire-draft";
import type { SessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";
import type { QuestionnaireChoice } from "@/systems/session/lib/session-questionnaire";

/** Digit keys select the first nine choices. */
const CHOICE_KEY_LIMIT = 9;

interface QuestionnaireOptionProps {
  choice: QuestionnaireChoice;
  index: number;
  selected: boolean;
  compact: boolean;
  disabled: boolean;
  onSelect: () => void;
}

function QuestionnaireOption({
  choice,
  index,
  selected,
  compact,
  disabled,
  onSelect,
}: QuestionnaireOptionProps) {
  const locale = useLocale();

  const { label, detail, recommended } = choice;
  const keyed = index < CHOICE_KEY_LIMIT;
  return (
    <ChoiceRow
      aria-keyshortcuts={keyed ? String(index + 1) : undefined}
      aria-pressed={selected}
      disabled={disabled}
      className={cn("items-start gap-2.5 px-1.5", compact ? "min-h-8 py-1" : "min-h-9 py-1.5")}
      data-choice-index={index}
      data-recommended={recommended || undefined}
      data-testid="clarification-dock-choice"
      title={detail}
      onClick={onSelect}
    >
      <ChoiceKey
        aria-hidden="true"
        className={cn(
          "size-5 border-line-strong bg-surface-2 text-muted-foreground",
          selected && "border-fg bg-fg text-canvas"
        )}
      >
        {selected ? <Check className="size-3.5" /> : keyed ? index + 1 : null}
      </ChoiceKey>
      <span
        className={cn(
          "flex min-w-0 flex-1 flex-col gap-0.5",
          !compact &&
            "[@media(max-height:780px)]:@xl:flex-row [@media(max-height:780px)]:@xl:items-baseline [@media(max-height:780px)]:@xl:gap-3"
        )}
      >
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1 text-body font-medium wrap-anywhere">
          {label}
          {recommended ? (
            <Pill className="font-normal" size="xs">
              {m.composer_recommended({}, { locale })}
            </Pill>
          ) : null}
        </span>
        {detail ? (
          <span
            className={cn(
              "text-meta text-muted-foreground",
              !compact && "[@media(max-height:780px)]:@max-xl:sr-only"
            )}
          >
            {detail}
          </span>
        ) : null}
      </span>
    </ChoiceRow>
  );
}

/**
 * The current question: title (card only), description, the agent's choices with their details and
 * recommendation, and the written answer. Selecting a choice only drafts it; the operator sends
 * every answer at once with the primary action.
 */
export function QuestionnaireQuestion({ model }: { model: SessionQuestionnaireModel }) {
  const locale = useLocale();

  const { answer, current, view } = model;
  const root = useRef<HTMLDivElement>(null);
  const ownWords = useRef<HTMLTextAreaElement>(null);
  const choices = current.choices;
  const { markedSet, select } = useQuestionnaireDraft(model);
  const { descriptionId, truncatedNoticeId, describedBy } = useQuestionnaireDescriptionIds(current);
  useQuestionnaireShortcuts(model, root, select);
  const compact = view === "panel";
  const focusChoice = (index: number) =>
    root.current?.querySelector<HTMLButtonElement>(`[data-choice-index="${index}"]`)?.focus();

  return (
    <div ref={root} className={cn("flex min-w-0 flex-col", compact ? "gap-2" : "gap-3")}>
      <div className="flex flex-col gap-1">
        {view === "card" ? (
          <h2
            aria-describedby={current.truncatedChoices > 0 ? truncatedNoticeId : undefined}
            className="text-heading font-semibold text-balance wrap-anywhere whitespace-pre-line text-fg-strong"
            data-testid="clarification-dock-question"
          >
            {current.title}
          </h2>
        ) : null}
        {current.description ? (
          <p
            className="text-small-body text-pretty whitespace-pre-line text-muted-foreground"
            data-testid="clarification-dock-description"
            id={descriptionId}
          >
            {current.description}
          </p>
        ) : null}
      </div>
      {choices.length ? (
        <ChoiceList
          aria-describedby={describedBy}
          aria-label={current.title}
          className="-mx-1.5 mt-0 gap-1"
          data-testid="clarification-dock-choices"
          role="group"
          onKeyDown={event => {
            if ((event.key !== "ArrowUp" && event.key !== "ArrowDown") || hasKeyModifier(event))
              return;
            event.preventDefault();
            const rows = [...event.currentTarget.querySelectorAll("button")];
            const from = rows.indexOf(event.target as HTMLButtonElement);
            const to = from + (event.key === "ArrowDown" ? 1 : -1);
            if (to === rows.length) ownWords.current?.focus();
            else rows[to]?.focus();
          }}
        >
          {choices.map((choice, index) => (
            <QuestionnaireOption
              key={choice.label}
              choice={choice}
              index={index}
              selected={current.multiple ? markedSet.has(index) : answer.choice === index}
              compact={compact}
              disabled={model.submitting || model.closed}
              onSelect={() => select(index)}
            />
          ))}
        </ChoiceList>
      ) : null}
      {current.truncatedChoices > 0 ? (
        <p
          id={truncatedNoticeId}
          data-testid="clarification-dock-truncated"
          className="text-small-body text-muted-foreground"
        >
          {current.truncatedChoices === 1
            ? m.composer_1_more_option_wasnt_shown({}, { locale })
            : m.composer_truncated_choices_more_options_werent_shown(
                { truncated_choices: current.truncatedChoices },
                { locale }
              )}
        </p>
      ) : null}
      {!current.choicesOnly && (
        <QuestionnaireWrittenAnswer
          model={model}
          ref={ownWords}
          descriptionId={descriptionId}
          focusLastChoice={() => focusChoice(choices.length - 1)}
        />
      )}
    </div>
  );
}

interface QuestionnaireWrittenAnswerProps {
  model: SessionQuestionnaireModel;
  ref: Ref<HTMLTextAreaElement>;
  descriptionId: string;
  focusLastChoice: () => void;
}

function QuestionnaireWrittenAnswer({
  model,
  ref,
  descriptionId,
  focusLastChoice,
}: QuestionnaireWrittenAnswerProps) {
  const locale = useLocale();

  const { answer, current, update } = model;
  const { choices } = current;
  // A multiple question keeps its marked set while the note is written, so the
  // note is a companion and not a replacement for the marks: the textarea
  // stays on screen beside the marked choices. Only a single question that
  // already owns a choice collapses its textarea into the use-my-answer
  // button, so the button is never a dead end for a multiple question.
  const custom = !current.multiple && answer.choice === undefined;
  if (!current.multiple && !custom && answer.text) {
    return (
      <Button
        className="justify-start gap-2"
        data-testid="clarification-dock-use-text"
        disabled={model.submitting || model.closed}
        onClick={() => update({ text: answer.text })}
        variant="quiet"
      >
        <PenLine aria-hidden="true" className="size-3.5" />{" "}
        {m.composer_use_my_answer({}, { locale })}
        <span className="min-w-0 truncate text-muted-foreground">{answer.text}</span>
      </Button>
    );
  }
  return (
    <ChoiceFree className="relative mt-0">
      <PenLine
        aria-hidden="true"
        className="pointer-events-none absolute top-2.5 left-3 size-3.5 text-subtle"
      />
      <ChoiceFreeTextarea
        aria-describedby={current.description ? descriptionId : undefined}
        aria-label={
          choices.length ? m.composer_write_your_own_answer({}, { locale }) : current.title
        }
        className={cn(
          "field-sizing-content max-h-28 min-h-9 resize-none pr-3 pl-9",
          !choices.length && "min-h-20"
        )}
        data-testid="clarification-dock-text-input"
        disabled={model.submitting}
        onChange={event => {
          // A multiple question's note merges with its marks, so a fast typist
          // never loses a character to a stale render.
          if (current.multiple) {
            model.note(event.target.value);
            return;
          }
          update({ text: event.target.value });
        }}
        onKeyDown={event => {
          if (event.key === "ArrowUp" && !hasKeyModifier(event) && !answer.text && choices.length) {
            event.preventDefault();
            focusLastChoice();
            return;
          }
          // Enter runs the primary action (Next or Send); Shift+Enter keeps a line break.
          if (event.key === "Enter" && !event.shiftKey && !isImeKey(event)) {
            event.preventDefault();
            model.advance();
          }
        }}
        placeholder={m.composer_write_your_own_answer_2({}, { locale })}
        readOnly={model.closed}
        ref={ref}
        rows={choices.length ? 1 : 3}
        value={current.multiple || custom ? answer.text : ""}
      />
    </ChoiceFree>
  );
}
