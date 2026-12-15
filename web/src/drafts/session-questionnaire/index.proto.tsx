import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Check, ChevronDown, ChevronUp, X } from "@compozy/ui/icons";

import { Button, ConfirmDialog, Receipt, StateGlyph } from "@compozy/ui";

import { SessionPrimaryAction } from "@/systems/session/components/session-primary-action";
import { sessionBadgeSignal } from "@/systems/session/lib/session-badge";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { SessionsWindow } from "../always-on-agents-shared/session-frame";
import { boardSession } from "../always-on-agents-shared/sessions-fixtures";
import { ActiveWork, Prompt, SessionInput, runtime, useSessionInput } from "./session-context";
import { RightRegion } from "../swarm-shared/right-region";
import { QuestionDock, QuestionPanel } from "./questionnaire";
import { useQuestionnaire, type QuestionnaireModel } from "./use-questionnaire";

export const meta = definePrototype({
  title: "Session questions",
  route: "/sessions/$id",
  surface: "Questions above the composer and in the right panel",
  states: [
    { id: "waiting", label: "Waiting for you · 10 questions" },
    { id: "optional", label: "Agent keeps working · 2 questions" },
    { id: "panel", label: "All questions · 2 answered" },
    { id: "single", label: "One written answer" },
    { id: "collapsed", label: "Collapsed · draft saved" },
    { id: "last", label: "Last question · 9 answered" },
    { id: "sent", label: "Answers sent · work resumes" },
    { id: "canceled", label: "Canceled · no answers sent" },
  ],
});

const sessionId = "export-spec";

function Result({ model }: { model: QuestionnaireModel }) {
  const [expanded, setExpanded] = useState(false);
  if (model.outcome === "canceled") {
    return (
      <Receipt icon={<X />} role="status" wrap>
        <b>{model.total === 1 ? "Question canceled" : "Questions canceled"}</b> · Nothing sent
      </Receipt>
    );
  }
  const ToggleIcon = expanded ? ChevronUp : ChevronDown;
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex items-center gap-1">
        <Receipt icon={<Check />} tone="allowed" role="status">
          <b>{model.total === 1 ? "Answer sent" : `${model.total} answers sent`}</b>
        </Receipt>
        <Button
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
          size="xs"
          variant="quiet"
        >
          {expanded ? "Hide" : "View"} <ToggleIcon aria-hidden="true" />
        </Button>
      </div>
      {expanded ? (
        <dl className="divide-y divide-line rounded-lg bg-card px-4 shadow-card">
          {model.request.questions.map((q, i) => (
            <div key={q.id} className="py-2 text-small-body">
              <dt className="text-muted-foreground">{q.title}</dt>
              <dd className="mt-0.5 wrap-anywhere whitespace-pre-wrap text-fg">
                {model.values[i]}
              </dd>
            </div>
          ))}
        </dl>
      ) : null}
    </div>
  );
}

function SessionDraft({ scene }: { scene: string }) {
  const model = useQuestionnaire(scene);
  const input = useSessionInput();
  const [finished, setFinished] = useState<"guide" | "answer" | "stopped" | null>(null);
  const scroll = useRef<HTMLDivElement>(null);
  const narrow = useMediaQuery("(max-width: 959px)");
  const canFitBothSidebars = useMediaQuery("(min-width: 1324px)");
  const { outcome, request, view, setView } = model;
  const optional = request.mode === "nonblocking";
  const pending = outcome === "pending";
  const waiting = pending && !optional;
  // Simulate the two independent tasks. Blocking questions schedule no work at all.
  const task = outcome === "sent" ? "answer" : optional ? "guide" : null;
  const working = task !== null && finished !== task && finished !== "stopped";
  useEffect(() => {
    if (!task || !working) return;
    const timer = window.setTimeout(() => setFinished(task), task === "guide" ? 18000 : 3500);
    return () => window.clearTimeout(timer);
  }, [task, working]);
  const badge = waiting
    ? "waiting-for-input"
    : working
      ? "running"
      : finished === "stopped"
        ? "stopped"
        : finished
          ? "done"
          : "idle";
  const title = optional ? "Write the export guide" : "Session export spec";
  const session: SessionPayload = {
    ...boardSession("s4"),
    id: sessionId,
    name: title,
    runtime: { ...boardSession("s4").runtime, effective: runtime },
    badge,
    board_column: waiting ? "needs_you" : working ? "working" : "done",
    parent_title: undefined,
    branch: undefined,
    pull_request: null,
    pull_request_lookup: null,
  };
  const signal = sessionBadgeSignal(session.badge);
  const glyph = <StateGlyph label={signal.displayLabel} size="sm" state={signal.state} />;
  const panel = view === "panel";
  const closeRail = narrow || (panel && !canFitBothSidebars);

  useLayoutEffect(() => {
    const transcript = scroll.current;
    if (transcript) transcript.scrollTop = transcript.scrollHeight;
  }, [outcome, view, input.messages.length, finished, closeRail]);

  return (
    <SessionsWindow
      key={closeRail ? "compact" : "full"}
      title={title}
      tabs={[{ id: sessionId, title, glyph }]}
      sessionBadge={waiting ? 1 : 0}
      railClosed={closeRail}
      rail={{
        extraSessions: { [sessionId]: session },
        runtimeLabel: row =>
          row.id === sessionId
            ? { provider: "claude", model: "Claude Opus 5.5", label: "Claude · Claude Opus 5.5" }
            : boardRuntimeFixture(row),
        groups: [
          {
            name: "compozy",
            count: 4,
            rows: [sessionId, "s9", "s14", "s17"],
            currentRow: sessionId,
          },
        ],
      }}
      topbar={{
        glyph,
        glyphPresentation: "state",
        crumb: title,
        actions: working ? (
          <SessionPrimaryAction
            controlsBusy={false}
            hasLiveGoal={false}
            isStopping={false}
            isUnarchiving={false}
            showStopAction
            showUnarchiveAction={false}
            onStop={() => setFinished("stopped")}
            onUnarchive={() => undefined}
          />
        ) : null,
      }}
    >
      <RightRegion
        panelTitle="Questions"
        panelMode={narrow ? "drawer" : "docked"}
        panelOpen={panel}
        onPanelOpenChange={open => setView(open ? "panel" : "card")}
        panel={<QuestionPanel model={model} />}
      >
        <div ref={scroll} className="flex min-h-0 flex-1 flex-col overflow-y-auto">
          <div className="mx-auto flex w-full max-w-3xl flex-col gap-3 px-5 py-3 sm:gap-5 sm:px-6 sm:py-6 [@media(max-height:780px)]:gap-3 [@media(max-height:780px)]:py-3">
            <Prompt>{request.prompt}</Prompt>
            <p className="text-transcript-message text-fg">{request.message}</p>
            {!pending ? <Result model={model} /> : null}
            {input.messages.map(message => (
              <Prompt key={message.id}>{message.text}</Prompt>
            ))}
            {finished === "guide" ? (
              <p className="text-transcript-message text-fg">
                The export instructions are ready. I left room for an example.
              </p>
            ) : null}
            {finished === "answer" ? (
              <p className="text-transcript-message text-fg">
                {optional
                  ? "I added your example to the guide."
                  : model.total === 1
                    ? "I added the note above the first message."
                    : "I added your choices to the export spec."}
              </p>
            ) : null}
            {working ? <ActiveWork /> : null}
          </div>
        </div>
        <SessionInput input={input}>{pending ? <QuestionDock model={model} /> : null}</SessionInput>
      </RightRegion>
      <ConfirmDialog
        open={model.confirming}
        onOpenChange={model.setConfirming}
        title={model.total === 1 ? "Cancel this question?" : "Cancel all questions?"}
        description={`Your ${model.count === 1 ? "draft answer" : `${model.count} draft answers`} will be discarded.${working ? " Claude will keep working." : waiting ? " Claude will stop here." : ""}`}
        cancelLabel="Keep answering"
        confirmLabel={model.total === 1 ? "Cancel question" : "Cancel questions"}
        tone="destructive"
        onConfirm={model.cancel}
      />
    </SessionsWindow>
  );
}

export default function SessionQuestions({ state }: PrototypeProps) {
  return <SessionDraft key={state} scene={state} />;
}
