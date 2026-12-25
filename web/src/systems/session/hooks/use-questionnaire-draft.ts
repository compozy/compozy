import { useEffect, useEffectEvent, useId } from "react";
import { isImeKey } from "@compozy/ui";

import type { SessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";

/** Digit keys select the first nine choices. */
const CHOICE_KEY_LIMIT = 9;

/** Focus in these targets owns its keys: digits stay text, Escape stays with the control. */
const KEY_OWNING_TARGETS = "input,textarea,select,[contenteditable=true],[role=dialog],[role=menu]";

/**
 * The draft a question carries: a single chosen choice, the marked set of a
 * multiple question, and the operator's own note. The marked set is a Set, so
 * a membership check stays constant-time over the choices.
 */
export function useQuestionnaireDraft(model: SessionQuestionnaireModel) {
  const { answer, current, mark, update } = model;
  const marked = answer.choices ?? [];
  const markedSet = new Set(marked);
  // A multiple question toggles a mark and keeps the typed note; a single one
  // picks exactly one choice. The toggle merges with the draft's own state, so
  // a mark never drops the note the operator wrote.
  const select = (choice: number) => {
    if (!current.multiple) {
      update({ text: answer.text, choice });
      return;
    }
    mark(choice, !markedSet.has(choice));
  };
  return { markedSet, select };
}

/**
 * The question's own keyboard surface: a digit drafts a choice and Escape
 * collapses the card. The shortcuts listen only on the focused session's own
 * surface, so a digit typed in the composer never selects a choice.
 */
export function useQuestionnaireShortcuts(
  model: SessionQuestionnaireModel,
  root: React.RefObject<HTMLDivElement | null>,
  select: (choice: number) => void
) {
  const { current, view } = model;
  const choices = current.choices;
  const focusChoice = (index: number) =>
    root.current?.querySelector<HTMLButtonElement>(`[data-choice-index="${index}"]`)?.focus();

  // A draft stays local until the explicit send. Digits from the composer or an editor never select.
  const handleShortcut = useEffectEvent((event: KeyboardEvent) => {
    if (
      event.defaultPrevented ||
      isImeKey(event) ||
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
}

/**
 * The ids a question's accessible description needs: the description's own id
 * and the truncation notice's instance-specific id. Several docks render at
 * once, so the notice needs its own id: a shared one would point a question at
 * another question's option count.
 */
export function useQuestionnaireDescriptionIds(current: {
  description?: string;
  truncatedChoices: number;
}) {
  const descriptionId = useId();
  const truncatedNoticeId = `${useId()}-truncated`;
  const describedBy =
    current.truncatedChoices > 0
      ? truncatedNoticeId
      : current.description
        ? descriptionId
        : undefined;
  return { descriptionId, truncatedNoticeId, describedBy };
}
