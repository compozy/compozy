import { useLayoutEffect, useRef } from "react";
import {
  ArrowRight,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  ListChecks,
  MessageCircleQuestion,
  PanelRight,
  PauseCircle,
} from "@compozy/ui/icons";

import { Button, Dock, cn } from "@compozy/ui";

import { PanelFrame } from "../swarm-shared/panel-frame";
import { QuestionBody } from "./question-body";
import type { QuestionnaireModel } from "./use-questionnaire";

type Props = { model: QuestionnaireModel };

function RequestStatus({ model }: Props) {
  const waiting = model.request.mode === "blocking";
  const Icon = waiting ? PauseCircle : MessageCircleQuestion;
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 text-meta font-medium",
        waiting ? "text-attn" : "text-muted-foreground"
      )}
    >
      <Icon aria-hidden="true" className="size-4" />
      {waiting ? "Waiting for you" : "Optional"}
    </span>
  );
}

function Steps({ model }: Props) {
  if (model.total === 1) return null;
  return (
    <nav aria-label="Questions" className="flex min-w-0 flex-1 gap-1">
      {model.request.questions.map((q, i) => {
        const active = i === model.index && (model.view !== "panel" || model.expanded);
        const filled = Boolean(model.values[i]);
        const label = `${i + 1}. ${q.title} · ${filled ? "Answered" : "Unanswered"}`;
        return (
          <Button
            key={q.id}
            aria-current={active ? "step" : undefined}
            aria-label={label}
            className="group/step h-5 min-w-0 flex-1 rounded-xs border-0 p-0 hover:bg-transparent"
            variant="ghost"
            onClick={() => model.goTo(i)}
            title={label}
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

function Actions({ model }: Props) {
  const { action, advance, canAdvance, showSend, goTo, index, total, view } = model;
  return (
    <Dock.Actions className="shrink-0 flex-wrap gap-1.5">
      <Button className="-ml-2 mr-auto" onClick={model.requestCancel} variant="quiet">
        Cancel
      </Button>
      {view === "card" && total > 1 && index > 0 ? (
        <Button variant="ghost" onClick={() => goTo(index - 1)}>
          <ChevronLeft aria-hidden="true" className="size-3.5" /> Back
        </Button>
      ) : null}
      <Button disabled={!canAdvance} onClick={advance} variant="primary">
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

export function QuestionDock({ model }: Props) {
  const { current, forward, index, setView, total, view } = model;
  const collapsed = view === "collapsed";
  if (view === "panel") return null;
  if (collapsed) {
    return (
      <Dock className="@container flex-row items-center gap-2 px-3 py-2" data-questionnaire="">
        <RequestStatus model={model} />
        <span className="min-w-0 flex-1 truncate text-meta text-muted-foreground">
          {total > 1 ? (
            <>
              <span className="@sm:hidden" aria-hidden="true">
                {model.count}/{total}
              </span>
              <span className="sr-only @sm:not-sr-only">
                {model.count} of {total} answered
              </span>
            </>
          ) : (
            current.title
          )}
        </span>
        <Button size="sm" variant="quiet" onClick={model.requestCancel}>
          Cancel
        </Button>
        <Button onClick={() => setView("card")} size="sm" variant="ghost">
          Show
          <ChevronUp aria-hidden="true" />
        </Button>
      </Dock>
    );
  }
  return (
    <Dock
      aria-label="Questions"
      className="@container min-h-0 max-h-[min(60dvh,32rem)] gap-0 overflow-y-auto p-0"
      data-questionnaire=""
      role="region"
    >
      <div className="shrink-0 px-4 pt-3">
        <Dock.Head className="flex-nowrap gap-2">
          <RequestStatus model={model} />
          {total > 1 ? (
            <Dock.Count className="border-l border-line-strong pl-2 text-meta text-muted-foreground">
              {index + 1} of {total}
            </Dock.Count>
          ) : null}
          <Button
            aria-label={
              total > 1 ? "View all questions in side panel" : "Open question in side panel"
            }
            className="ml-auto shrink-0"
            onClick={model.openPanel}
            size="sm"
            variant="quiet"
          >
            <PanelRight aria-hidden="true" />
            <span className="hidden @xs:inline">{total > 1 ? "View all" : "Open in panel"}</span>
          </Button>
          <Button
            aria-label="Collapse questions"
            onClick={() => setView("collapsed")}
            size="icon-sm"
            variant="quiet"
          >
            <ChevronDown aria-hidden="true" />
          </Button>
        </Dock.Head>
        <Steps model={model} />
      </div>
      <div
        key={current.id}
        className="min-h-18 flex-1 overflow-x-hidden overflow-y-auto px-4 pt-2 pb-3"
      >
        <div
          className={cn(
            "animate-in duration-base fade-in motion-reduce:animate-none",
            forward ? "slide-in-from-right-2" : "slide-in-from-left-2"
          )}
        >
          <QuestionBody model={model} />
        </div>
      </div>
      <div className="shrink-0 border-t border-line px-4 py-2.5">
        <Actions model={model} />
      </div>
      <span className="sr-only" aria-live="polite">
        {index + 1} of {total}. {current.title}
      </span>
    </Dock>
  );
}

export function QuestionPanel({ model }: Props) {
  const active = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const item = active.current;
    item?.scrollIntoView({ block: "nearest" });
    item?.querySelector("button")?.focus({ preventScroll: true });
  }, [model.index, model.expanded]);

  return (
    <PanelFrame
      icon={<ListChecks aria-hidden="true" className="size-4" />}
      title="Questions"
      titleAccessory={
        <span className="text-meta text-subtle tabular-nums" role="status">
          {model.count} of {model.total} answered
        </span>
      }
      onClose={() => model.setView("card")}
      header={
        <div className="flex items-center gap-4 px-4 py-2.5">
          <RequestStatus model={model} />
          <Steps model={model} />
        </div>
      }
      footer={
        <div className="px-4 py-3">
          <Actions model={model} />
        </div>
      }
    >
      <div className="divide-y divide-line px-4" data-questionnaire="">
        {model.request.questions.map((q, i) => {
          const open = i === model.index && model.expanded;
          const value = model.values[i];
          return (
            <div className="scroll-my-2" key={q.id} ref={open ? active : undefined}>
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
                  {value && !open ? <Check aria-label="Answered" className="size-3" /> : i + 1}
                </span>
                <span className="min-w-0 flex-1">
                  <span className={cn("block text-body", open && "font-semibold text-fg-strong")}>
                    {q.title}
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
                <div className="pb-3 pl-8.5 pr-1">
                  <QuestionBody model={model} />
                </div>
              ) : null}
            </div>
          );
        })}
      </div>
    </PanelFrame>
  );
}
