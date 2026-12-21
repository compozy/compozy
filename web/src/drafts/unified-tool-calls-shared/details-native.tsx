import { Circle, CircleCheck, CircleDot, Globe } from "@compozy/ui/icons";

import { CopyIconButton, ToolCallStatusIcon, cn } from "@compozy/ui";

import { toolFamily, verbFor } from "./details";
import { StructuredDetails } from "./details-mcp";
import { ToolIcon } from "./tool-icon";
import { ToolTarget, WebTarget } from "./tool-target";
import { codePanel, panelHeader, rail, rowAxis } from "./transcript-layout";
import type { PlanItem, ToolFixture } from "./types";
import { useTranscriptCopy } from "./use-transcript-copy";

const planStatusIcons = { done: CircleCheck, inProgress: CircleDot, pending: Circle };

function PlanChecklist({ todos }: { todos: readonly PlanItem[] }) {
  const t = useTranscriptCopy();
  return (
    <ul className={cn(codePanel, "divide-y divide-line-soft")}>
      {todos.map(({ status, text }) => {
        const Icon = planStatusIcons[status];
        return (
          <li key={text} className="flex items-center gap-2 px-2.5 py-1.5">
            <Icon
              aria-hidden="true"
              className={cn(
                "size-3.5 shrink-0 text-faint",
                status === "inProgress" && "text-brand-strong",
                status === "done" && "text-success"
              )}
            />
            <span
              className={cn(
                "min-w-0 flex-1 text-small-body wrap-anywhere text-fg-2",
                status === "inProgress" && "font-medium text-fg"
              )}
            >
              {text}
            </span>
            <span className="shrink-0 text-transcript-caption text-subtle">{t[status]}</span>
          </li>
        );
      })}
    </ul>
  );
}

function DelegationStep({ step }: { step: ToolFixture }) {
  const t = useTranscriptCopy();
  const failed = step.outcome === "failed";
  return (
    <li className="relative min-w-0">
      <div className={cn(rowAxis, "min-h-[26px] py-0.5")}>
        <ToolIcon family={toolFamily(step)} server={step.server} toolName={step.toolName} />
        <span className="flex min-w-0 flex-1 items-center gap-1.5">
          <span className="shrink-0 font-medium text-fg-2">{verbFor(step, t)}</span>
          <ToolTarget call={step} t={t} />
        </span>
        <span
          className={cn(
            "inline-flex shrink-0 items-center gap-1 text-transcript-caption text-faint",
            failed && "text-destructive"
          )}
        >
          {failed || step.outcome === "running" ? (
            <ToolCallStatusIcon status={failed ? "failed" : "running"} />
          ) : null}
          {t[step.outcome]}
        </span>
      </div>
      {step.error ? (
        <p className="ml-8 pb-1 text-transcript-meta wrap-anywhere text-subtle">{step.error}</p>
      ) : null}
    </li>
  );
}

function PageDetails({ call, url }: { call: ToolFixture; url: string }) {
  return (
    <section className={codePanel}>
      <div className={panelHeader}>
        <Globe className="size-3.5 shrink-0 text-brand-strong" aria-hidden="true" />
        <span className="flex min-w-0 flex-1 text-small-body">
          <WebTarget url={url} />
        </span>
        {call.httpStatus !== undefined ? (
          <span className="shrink-0 font-mono text-transcript-caption text-fg-2 tabular-nums">
            HTTP {call.httpStatus}
          </span>
        ) : null}
        <CopyIconButton value={url} className="text-subtle" />
      </div>
      {call.pageTitle || call.output ? (
        <div className="max-h-48 space-y-1 overflow-auto px-3 py-2 wrap-anywhere">
          {call.pageTitle ? (
            <p className="text-small-body font-medium text-fg">{call.pageTitle}</p>
          ) : null}
          {call.output ? <p className="text-transcript-meta text-subtle">{call.output}</p> : null}
        </div>
      ) : null}
    </section>
  );
}

export function NativeDetails({ call }: { call: ToolFixture }) {
  const t = useTranscriptCopy();
  if (call.todos) return <PlanChecklist todos={call.todos} />;
  if (call.steps?.length) {
    return (
      <div className="min-w-0">
        <ol className={cn(rail, "before:top-3")}>
          {call.steps.map(step => (
            <DelegationStep step={step} key={step.id} />
          ))}
        </ol>
        {call.output ? (
          <p className="mt-1 ml-8 text-transcript-meta leading-5 wrap-anywhere text-fg-2">
            {call.output}
          </p>
        ) : null}
      </div>
    );
  }
  if ((call.category === "fetch" || call.category === "browser") && call.target) {
    return <PageDetails call={call} url={call.target} />;
  }
  if (call.category === "monitor" && call.input?.kind === "pull_request") {
    return (
      <StructuredDetails
        call={{ ...call, input: { ...call.input, condition: t.checksAndReviews } }}
      />
    );
  }
  return <StructuredDetails call={call} />;
}
