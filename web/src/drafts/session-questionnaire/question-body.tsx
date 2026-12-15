import { useEffect, useEffectEvent, useId, useRef } from "react";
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

import type { QuestionnaireModel } from "./use-questionnaire";

export function QuestionBody({ model }: { model: QuestionnaireModel }) {
  const { answer, current, update, view } = model;
  const ownWords = useRef<HTMLTextAreaElement>(null);
  const group = useRef<HTMLDivElement>(null);
  const descriptionId = useId();
  const options = current.options ?? [];
  const select = (choice: number) => update({ text: answer.text, choice });
  const custom = answer.choice === undefined;
  const compact = view === "panel";

  // A draft is local until explicit submission. Never take digits from the composer or an editor.
  const handleShortcut = useEffectEvent((event: KeyboardEvent) => {
    if (
      event.defaultPrevented ||
      event.isComposing ||
      event.repeat ||
      model.confirming ||
      event.ctrlKey ||
      event.metaKey ||
      event.altKey ||
      event.shiftKey
    )
      return;
    const target = event.target;
    if (
      target instanceof Element &&
      target.closest("input,textarea,[contenteditable=true],[role=dialog] input,[role=menu]")
    )
      return;
    if (
      target !== document.body &&
      target instanceof Element &&
      !target.closest("[data-questionnaire]")
    )
      return;
    if (view === "card" && event.key === "Escape") {
      event.preventDefault();
      model.setView("collapsed");
      return;
    }
    const choice = Number(event.key) - 1;
    if (!options[choice]) return;
    event.preventDefault();
    select(choice);
    group.current?.querySelectorAll("button")[choice]?.focus();
  });
  useEffect(() => {
    document.addEventListener("keydown", handleShortcut);
    return () => document.removeEventListener("keydown", handleShortcut);
  }, []);

  return (
    <div className={cn("flex min-w-0 flex-col", compact ? "gap-2" : "gap-3")}>
      <div className="flex flex-col gap-1">
        {view === "card" ? (
          <h2 className="text-heading font-semibold text-balance text-fg-strong">
            {current.title}
          </h2>
        ) : null}
        {current.description ? (
          <p className="text-small-body text-pretty text-muted-foreground" id={descriptionId}>
            {current.description}
          </p>
        ) : null}
      </div>
      {options.length ? (
        <ChoiceList
          aria-describedby={current.description ? descriptionId : undefined}
          aria-label={current.title}
          className="-mx-1.5 mt-0 gap-1"
          ref={group}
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
          {options.map(({ label, detail, recommended }, index) => {
            const selected = answer.choice === index;
            return (
              <ChoiceRow
                aria-keyshortcuts={String(index + 1)}
                aria-pressed={selected}
                className={cn(
                  "items-start gap-2.5 px-1.5",
                  compact ? "min-h-8 py-1" : "min-h-9 py-1.5"
                )}
                key={label}
                title={detail}
                onClick={() => select(index)}
              >
                <ChoiceKey
                  aria-hidden="true"
                  className={cn(
                    "size-5 border-line-strong bg-surface-2 text-muted-foreground",
                    selected && "border-fg bg-fg text-canvas"
                  )}
                >
                  {selected ? <Check className="size-3.5" /> : index + 1}
                </ChoiceKey>
                <span
                  className={cn(
                    "flex min-w-0 flex-1 flex-col gap-0.5",
                    !compact &&
                      "[@media(max-height:780px)]:@xl:flex-row [@media(max-height:780px)]:@xl:items-baseline [@media(max-height:780px)]:@xl:gap-3"
                  )}
                >
                  <span className="flex flex-wrap items-center gap-x-2 gap-y-1 text-body font-medium">
                    {label}
                    {recommended ? (
                      <Pill size="xs" className="font-normal">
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
          })}
        </ChoiceList>
      ) : null}
      {!custom && answer.text ? (
        <Button
          className="justify-start gap-2"
          variant="quiet"
          onClick={() => update({ text: answer.text })}
        >
          <PenLine aria-hidden="true" className="size-3.5" /> Use my answer
          <span className="min-w-0 truncate text-muted-foreground">{answer.text}</span>
        </Button>
      ) : (
        <ChoiceFree className="relative mt-0">
          <PenLine
            aria-hidden="true"
            className="pointer-events-none absolute top-2.5 left-3 size-3.5 text-subtle"
          />
          <ChoiceFreeTextarea
            ref={ownWords}
            aria-label={options.length ? "Write your own answer" : current.title}
            aria-describedby={current.description ? descriptionId : undefined}
            className={cn(
              "field-sizing-content max-h-28 min-h-9 resize-none pr-3 pl-9",
              !options.length && "min-h-20"
            )}
            onChange={event => update({ text: event.target.value })}
            onKeyDown={event => {
              if (event.key === "ArrowUp" && !answer.text && options.length) {
                event.preventDefault();
                group.current?.querySelectorAll("button")[options.length - 1]?.focus();
              }
            }}
            placeholder="Write your own answer…"
            rows={options.length ? 1 : 3}
            value={custom ? answer.text : ""}
          />
        </ChoiceFree>
      )}
    </div>
  );
}
