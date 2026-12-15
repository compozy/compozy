import { type Ref, useEffect, useEffectEvent, useId, useRef } from "react";
import { Check, PenLine } from "@compozy/ui/icons";

import {
  Button,
  ChoiceFree,
  ChoiceFreeTextarea,
  ChoiceKey,
  ChoiceList,
  ChoiceRow,
  Pill,
  cn,
} from "@compozy/ui";

import type { SessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";
import type { QuestionnaireChoice } from "@/systems/session/lib/session-questionnaire";

/** Digit keys select the first nine choices. */
const CHOICE_KEY_LIMIT = 9;

/** Focus in these targets owns its keys: digits stay text, Escape stays with the control. */
const KEY_OWNING_TARGETS = "input,textarea,select,[contenteditable=true],[role=dialog],[role=menu]";

interface QuestionnaireOptionProps {
  choice: QuestionnaireChoice;
  index: number;
  selected: boolean;
  /** A multiple question marks a set of choices; a single one picks exactly one. */
  multiple: boolean;
  compact: boolean;
  disabled: boolean;
  onSelect: () => void;
}

function QuestionnaireOption({
  choice,
  index,
  selected,
  multiple,
  compact,
  disabled,
  onSelect,
}: QuestionnaireOptionProps) {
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
              Recommended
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
  const { answer, current, update, view } = model;
  const root = useRef<HTMLDivElement>(null);
  const ownWords = useRef<HTMLTextAreaElement>(null);
  const descriptionId = useId();
  const choices = current.choices;
  const compact = view === "panel";
  const focusChoice = (index: number) =>
    root.current?.querySelector<HTMLButtonElement>(`[data-choice-index="${index}"]`)?.focus();
  // A multiple question toggles a mark and keeps the typed note; a single one
  // picks exactly one choice.
  const select = (choice: number) => {
    if (!current.multiple) {
      update({ text: answer.text, choice });
      return;
    }
    const marked = answer.choices ?? [];
    const next = marked.includes(choice)
      ? marked.filter(index => index !== choice)
      : [...marked, choice];
    update({ text: answer.text, choices: next });
  };
  // The truncation notice is instance-specific: several docks render at once,
  // so a shared id would point a question at another question's option count.
  const truncatedNoticeId = `${useId()}-truncated`;
  const describedBy =
    current.truncatedChoices > 0
      ? truncatedNoticeId
      : current.description
        ? descriptionId
        : undefined;

  // A draft stays local until the explicit send. Digits from the composer or an editor never select.
  const handleShortcut = useEffectEvent((event: KeyboardEvent) => {
    if (
      event.defaultPrevented ||
      event.isComposing ||
      event.repeat ||
      model.confirming ||
      model.submitting ||
      event.ctrlKey ||
      event.metaKey ||
      event.altKey ||
      event.shiftKey
    )
      return;
    const target = event.target;
    if (target instanceof Element && target.closest(KEY_OWNING_TARGETS)) return;
    if (
      target !== document.body &&
      target instanceof Element &&
      !root.current?.closest("[data-questionnaire]")?.contains(target)
    )
      return;
    if (view === "card" && event.key === "Escape") {
      event.preventDefault();
      model.setCollapsed(true);
      return;
    }
    const choice = Number(event.key) - 1;
    if (!Number.isInteger(choice) || choice < 0 || choice >= CHOICE_KEY_LIMIT) return;
    if (!choices[choice]) return;
    event.preventDefault();
    select(choice);
    focusChoice(choice);
  });
  useEffect(() => {
    if (!model.shortcuts) return undefined;
    document.addEventListener("keydown", handleShortcut);
    return () => document.removeEventListener("keydown", handleShortcut);
  }, [model.shortcuts]);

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
            if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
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
              selected={
                current.multiple ? (answer.choices ?? []).includes(index) : answer.choice === index
              }
              multiple={current.multiple}
              compact={compact}
              disabled={model.submitting}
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
            ? "1 more option wasn’t shown."
            : `${current.truncatedChoices} more options weren’t shown.`}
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
  const { answer, current, update } = model;
  const { choices } = current;
  // A multiple question keeps its marked set while the note is written, so the
  // note is a companion and not a replacement for the marks.
  const custom = current.multiple ? false : answer.choice === undefined;
  if (!custom && answer.text) {
    return (
      <Button
        className="justify-start gap-2"
        data-testid="clarification-dock-use-text"
        disabled={model.submitting}
        onClick={() => update({ text: answer.text })}
        variant="quiet"
      >
        <PenLine aria-hidden="true" className="size-3.5" /> Use my answer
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
        aria-label={choices.length ? "Write your own answer" : current.title}
        className={cn(
          "field-sizing-content max-h-28 min-h-9 resize-none pr-3 pl-9",
          !choices.length && "min-h-20"
        )}
        data-testid="clarification-dock-text-input"
        disabled={model.submitting}
        onChange={event =>
          update(
            current.multiple
              ? { text: event.target.value, choices: answer.choices }
              : { text: event.target.value }
          )
        }
        onKeyDown={event => {
          if (event.key === "ArrowUp" && !answer.text && choices.length) {
            event.preventDefault();
            focusLastChoice();
            return;
          }
          // Enter runs the primary action (Next or Send); Shift+Enter keeps a line break.
          if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
            event.preventDefault();
            model.advance();
          }
        }}
        placeholder="Write your own answer…"
        ref={ref}
        rows={choices.length ? 1 : 3}
        value={custom ? answer.text : ""}
      />
    </ChoiceFree>
  );
}
