/** One task, from the preview to its result. The screen stays; only its body and its actions change. */
import { ArrowLeft, RefreshCw, RotateCcw, TriangleAlert } from "@compozy/ui/icons";
import { useEffect, useState } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Markdown,
  MetaLine,
  Skeleton,
  Spinner,
} from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { FIRST_RUN_COPY, type FirstTask } from "./copy";
import { TaskActions } from "./task-actions";
import { canRun, isEditable, PROVIDER, type TaskPhase, type TaskProvider } from "./task-model";
import { TaskInputs } from "./task-scope";

/** The run on screen started twelve seconds ago. */
const STARTED_AT = 12;

export function FirstRunTask({
  task,
  phase,
  provider,
  signedOut,
  previewChanged,
  text,
  onText,
  onSignIn,
  onProvider,
  onPhase,
  onBack,
}: {
  task: FirstTask;
  phase: TaskPhase;
  provider: TaskProvider;
  /** From the status of the provider, never from a failed run. */
  signedOut: boolean;
  /** The start was refused because the files or the model are not the ones of the preview. */
  previewChanged: boolean;
  text: string;
  onText: (text: string) => void;
  onSignIn: () => void;
  onProvider: (provider: TaskProvider) => void;
  onPhase: (phase: TaskPhase) => void;
  onBack: () => void;
}) {
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-4 py-6 sm:px-6">
          <TaskHeader onBack={onBack} phase={phase} provider={provider} task={task} />
          <EndedNotice phase={phase} />
          {phase === "preview" ? (
            <PreviewNotices changed={previewChanged} onSignIn={onSignIn} signedOut={signedOut} />
          ) : null}
          {isEditable(phase) ? (
            <TaskInputs
              changed={previewChanged}
              onText={onText}
              provider={provider}
              task={task}
              text={text}
            />
          ) : (
            <TaskOutput phase={phase} project={task.reads === "project"} />
          )}
        </div>
      </div>
      <TaskActions
        onBack={onBack}
        onPhase={onPhase}
        onProvider={onProvider}
        phase={phase}
        provider={provider}
        ready={canRun({ task, provider, signedOut, text })}
      />
    </div>
  );
}

function TaskHeader({
  task,
  phase,
  provider,
  onBack,
}: {
  task: FirstTask;
  phase: TaskPhase;
  provider: TaskProvider;
  onBack: () => void;
}) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const { name, model } = PROVIDER[provider];
  return (
    <header className="flex flex-col items-start gap-1">
      {phase === "running" ? null : (
        <Button className="-ms-2 mb-1.5" onClick={onBack} size="sm" type="button" variant="ghost">
          <ArrowLeft aria-hidden="true" />
          {t.back}
        </Button>
      )}
      <h1 className="text-display-2xl font-semibold text-balance text-fg-strong">{task.title}</h1>
      {isEditable(phase) ? (
        <p className="text-small-body text-pretty text-muted-foreground">{task.line}</p>
      ) : (
        <MetaLine className="text-small-body text-muted-foreground">
          <MetaLine.Item>{`${name} · ${model}`}</MetaLine.Item>
          <MetaLine.Item>{task.reads === "project" ? t.readsProject : t.readsText}</MetaLine.Item>
        </MetaLine>
      )}
    </header>
  );
}

/** Why the last run has no result. */
function EndedNotice({ phase }: { phase: TaskPhase }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  if (phase === "failed") {
    return (
      <Alert variant="warning">
        <TriangleAlert aria-hidden="true" className="size-4" />
        <AlertTitle>{t.failedTitle}</AlertTitle>
        <AlertDescription>{t.failedBody}</AlertDescription>
      </Alert>
    );
  }
  if (phase !== "interrupted") return null;
  return (
    <Alert variant="neutral">
      <RotateCcw aria-hidden="true" className="size-4" />
      <AlertTitle>{t.interruptedTitle}</AlertTitle>
      <AlertDescription>{t.interruptedBody}</AlertDescription>
    </Alert>
  );
}

function PreviewNotices({
  changed,
  signedOut,
  onSignIn,
}: {
  changed: boolean;
  signedOut: boolean;
  onSignIn: () => void;
}) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  return (
    <>
      {changed ? (
        <Alert variant="neutral">
          <RefreshCw aria-hidden="true" className="size-4" />
          <AlertTitle>{t.changedTitle}</AlertTitle>
          <AlertDescription>{t.changedBody}</AlertDescription>
        </Alert>
      ) : null}
      {signedOut ? (
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>{t.signedOutTitle}</AlertTitle>
          <AlertDescription>{t.signedOutBody}</AlertDescription>
          <AlertActions>
            <Button onClick={onSignIn} size="xs" type="button" variant="secondary">
              {t.signIn}
            </Button>
          </AlertActions>
        </Alert>
      ) : null}
    </>
  );
}

function TaskOutput({ phase, project }: { phase: TaskPhase; project: boolean }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  if (phase === "running") return <RunningBody project={project} />;
  return <Markdown className="rounded-lg bg-card px-5 py-4.5 shadow-card">{t.result}</Markdown>;
}

function RunningBody({ project }: { project: boolean }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const [seconds, setSeconds] = useState(STARTED_AT);
  useEffect(() => {
    const timer = window.setInterval(() => setSeconds(value => value + 1), 1000);
    return () => window.clearInterval(timer);
  }, []);
  return (
    <section className="overflow-hidden rounded-lg bg-card shadow-card">
      <div
        className="flex items-center gap-2.5 border-b border-line-soft px-5 py-3.5"
        role="status"
      >
        <Spinner className="size-4" />
        <span className="min-w-0 flex-1 text-small-body text-fg">
          {project ? t.running : t.runningText}
        </span>
        <span aria-hidden="true" className="text-small-body text-subtle tabular-nums">
          {`${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`}
        </span>
      </div>
      <div aria-hidden="true" className="flex flex-col gap-3.5 px-5 py-5">
        {[88, 96, 54, 0, 30, 91, 84, 62].map((width, line) =>
          width === 0 ? (
            <span className="h-1" key={line} />
          ) : (
            <Skeleton className="h-4" key={line} style={{ width: `${width}%` }} />
          )
        )}
      </div>
    </section>
  );
}
