/**
 * `choice` node (AffectUI `decision-card-clean.tsx`): a question with 2–5 numbered options and an
 * optional "Recommended" chip. When the host runs `prompt_session` actions, an option press (or
 * keys `1`–`5`) sends a `prompt_session` action with the option title; the host opens the
 * send-to-session confirm. Otherwise the options are static rows.
 */
import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { ChevronRight } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { Pill } from "../../pill";
import { useBlockActions } from "../hooks/use-block-context";
import type { ChoiceNode, ChoiceOption } from "../types";

const ROW_CLASS = "flex min-h-12 w-full items-start gap-3 px-3.5 py-2.5 text-left";
const LIST_CLASS =
  "m-0 flex list-none flex-col divide-y divide-line-soft overflow-hidden rounded-md border border-line-soft p-0";

function OptionBody({ option, index }: { option: ChoiceOption; index: number }) {
  return (
    <>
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
            <Pill className="rounded-xxs px-1.5 font-medium" form="tint" size="xs" tone="info">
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
    </>
  );
}

function ChoiceFrame({ question, children }: { question: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-2.5" data-slot="component-block-choice">
      <p className="m-0 text-small-body leading-5 font-medium text-fg-strong [overflow-wrap:anywhere]">
        {question}
      </p>
      {children}
    </div>
  );
}

function InteractiveChoice({
  question,
  options,
  onChoose,
}: {
  question: string;
  options: readonly ChoiceOption[];
  onChoose: (option: ChoiceOption) => void;
}) {
  const [focused, setFocused] = useState(() =>
    Math.max(
      0,
      options.findIndex(option => option.recommended)
    )
  );
  const [pickedId, setPickedId] = useState<string | null>(null);
  const listRef = useRef<HTMLDivElement>(null);

  const choose = (option: ChoiceOption) => {
    setPickedId(option.id);
    onChoose(option);
  };

  const moveFocus = (next: number) => {
    setFocused(next);
    listRef.current?.querySelector<HTMLButtonElement>(`[data-choice-row="${next}"]`)?.focus();
  };

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const pressed = Number(event.key);
    const byNumber = pressed >= 1 ? options[pressed - 1] : undefined;
    if (byNumber) choose(byNumber);
    else if (event.key === "ArrowDown") moveFocus(Math.min(options.length - 1, focused + 1));
    else if (event.key === "ArrowUp") moveFocus(Math.max(0, focused - 1));
    else if (event.key === "Home") moveFocus(0);
    else if (event.key === "End") moveFocus(options.length - 1);
    else return;
    event.preventDefault();
  };

  return (
    <ChoiceFrame question={question}>
      <div
        aria-label={question}
        className={LIST_CLASS}
        onKeyDown={onKeyDown}
        ref={listRef}
        role="listbox"
      >
        {options.map((option, index) => (
          <button
            aria-keyshortcuts={String(index + 1)}
            aria-selected={focused === index}
            className={cn(
              "group cursor-pointer bg-transparent transition-colors duration-100 hover:bg-surface-2/65 focus-visible:shadow-focus-inset focus-visible:outline-none",
              ROW_CLASS,
              pickedId === option.id && "bg-surface-2/75"
            )}
            data-choice-row={index}
            data-slot="component-block-choice-option"
            key={option.id}
            onClick={() => choose(option)}
            onFocus={() => setFocused(index)}
            role="option"
            tabIndex={focused === index ? 0 : -1}
            type="button"
          >
            <OptionBody index={index} option={option} />
            <ChevronRight
              aria-hidden="true"
              className="mt-1 size-3.5 shrink-0 text-faint transition-transform duration-150 group-hover:translate-x-0.5 group-hover:text-fg"
            />
          </button>
        ))}
      </div>
    </ChoiceFrame>
  );
}

export function ChoiceNodeView({ question, options }: ChoiceNode["props"]) {
  const { available, onAction } = useBlockActions();
  const capped = options.slice(0, 5);
  if (capped.length === 0) return null;

  if (onAction && available.has("prompt_session")) {
    return (
      <InteractiveChoice
        onChoose={option =>
          onAction({
            id: `choice:${option.id}`,
            title: option.title,
            kind: "prompt_session",
            content: option.title,
          })
        }
        options={capped}
        question={question}
      />
    );
  }

  return (
    <ChoiceFrame question={question}>
      <ol aria-label={question} className={LIST_CLASS}>
        {capped.map((option, index) => (
          <li className={ROW_CLASS} data-slot="component-block-choice-option" key={option.id}>
            <OptionBody index={index} option={option} />
          </li>
        ))}
      </ol>
    </ChoiceFrame>
  );
}
