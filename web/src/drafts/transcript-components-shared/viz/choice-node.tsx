/**
 * AffectUI `decision-card-clean.tsx` port for agent decision choices inside a card.
 *
 * Displays the question followed by numbered option rows (`1`–`5`) with an optional
 * `"Recommended"` chip. Clicking an option (or pressing `1`–`5` / `Enter`) dispatches a
 * `prompt_session` `TranscriptAction` through `onAction`, routing through the exact same
 * `SendToSessionDialog` confirmation flow as button actions.
 */
import { ChevronRight } from "@compozy/ui/icons";
import { useRef, useState, type KeyboardEvent } from "react";

import { Pill, cn } from "@compozy/ui";

import type { ChoiceNode, ChoiceOption, TranscriptAction } from "../types";

export function ChoiceNodeView({
  question,
  options,
  onAction,
}: ChoiceNode["props"] & {
  onAction?: (action: TranscriptAction) => boolean | void;
}) {
  const capped = options.slice(0, 5);
  const defaultFocus = Math.max(
    0,
    capped.findIndex(o => o.recommended)
  );
  const [focusedIndex, setFocusedIndex] = useState(defaultFocus);
  const [pickedId, setPickedId] = useState<string | null>(null);
  const listRef = useRef<HTMLDivElement>(null);

  if (capped.length === 0) return null;

  const choose = (option: ChoiceOption) => {
    setPickedId(option.id);
    onAction?.({
      id: `choice-${option.id}`,
      title: option.title,
      kind: "prompt_session",
      content: option.prompt ?? `Let's go with "${option.title}".`,
    });
  };

  const moveFocus = (next: number) => {
    setFocusedIndex(next);
    listRef.current?.querySelector<HTMLButtonElement>(`[data-choice-row="${next}"]`)?.focus();
  };

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const n = Number(e.key);
    if (n >= 1 && n <= capped.length) {
      e.preventDefault();
      choose(capped[n - 1]!);
      return;
    }
    if (e.key === "ArrowDown") {
      e.preventDefault();
      moveFocus(Math.min(capped.length - 1, focusedIndex + 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      moveFocus(Math.max(0, focusedIndex - 1));
    } else if (e.key === "Home") {
      e.preventDefault();
      moveFocus(0);
    } else if (e.key === "End") {
      e.preventDefault();
      moveFocus(capped.length - 1);
    }
  };

  return (
    <div className="flex min-w-0 flex-col gap-2.5" data-slot="component-block-choice">
      <p className="m-0 text-small-body leading-5 font-medium text-fg-strong [overflow-wrap:anywhere]">
        {question}
      </p>
      <div
        aria-label={question}
        className="flex flex-col divide-y divide-line-soft overflow-hidden rounded-md border border-line-soft"
        onKeyDown={onKeyDown}
        ref={listRef}
        role="listbox"
      >
        {capped.map((option, index) => {
          const isPicked = pickedId === option.id;
          return (
            <button
              aria-keyshortcuts={String(index + 1)}
              aria-selected={focusedIndex === index}
              className={cn(
                "group flex min-h-12 w-full cursor-pointer items-start gap-3 bg-transparent px-3.5 py-2.5 text-left transition-colors duration-100 hover:bg-surface-2/65 focus-visible:shadow-focus-inset focus-visible:outline-none",
                isPicked && "bg-surface-2/75"
              )}
              data-choice-row={index}
              key={option.id}
              onClick={() => choose(option)}
              onFocus={() => setFocusedIndex(index)}
              role="option"
              tabIndex={focusedIndex === index ? 0 : -1}
              type="button"
            >
              <span
                aria-hidden="true"
                className="mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-xxs bg-surface-2 text-count font-medium text-subtle tabular-nums shadow-hairline-inset transition-colors group-hover:bg-card group-hover:text-fg"
              >
                {index + 1}
              </span>
              <span className="min-w-0 flex-1">
                <span className="flex flex-wrap items-center gap-2">
                  <span className="text-small-body leading-5 font-medium text-fg-strong [overflow-wrap:anywhere]">
                    {option.title}
                  </span>
                  {option.recommended ? (
                    <Pill
                      className="rounded-xxs px-1.5 font-medium"
                      form="tint"
                      size="xs"
                      tone="info"
                    >
                      Recommended
                    </Pill>
                  ) : null}
                </span>
                {option.summary ? (
                  <span className="mt-0.5 block text-meta leading-4 text-muted-foreground [overflow-wrap:anywhere]">
                    {option.summary}
                  </span>
                ) : null}
              </span>
              <ChevronRight
                aria-hidden="true"
                className="mt-1 size-3.5 shrink-0 text-faint transition-transform duration-150 group-hover:translate-x-0.5 group-hover:text-fg"
              />
            </button>
          );
        })}
      </div>
    </div>
  );
}
