import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { LayoutDashboard } from "@compozy/ui/icons";
import { useEffect, useState } from "react";

import { CatalogEmptyState } from "@/components/catalog-empty-state";
import { Button } from "@compozy/ui";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { DraftLanguage } from "../always-on-parity-shared/locale";
import { PROJECT } from "../always-on-parity-shared/world";
import { FIRST_RUN_COPY, type FirstTask, type GoalId } from "./copy";
import { FirstRunGoals, FirstRunLoading } from "./goals";
import { FirstRunTask } from "./task";
import type { TaskPhase, TaskProvider } from "./task-model";

export const meta = definePrototype({
  title: "First run",
  spec: "always-on-parity",
  surface: "Home, first run (S27)",
  route: "/",
  states: [
    { id: "goals", label: "Choose a goal" },
    { id: "tasks", label: "The three tasks of a goal" },
    { id: "preview", label: "Preview of a task that reads the project" },
    { id: "preview-text", label: "Preview of a task that reads pasted text" },
    { id: "no-read-only", label: "The provider has no read-only mode" },
    { id: "preview-changed", label: "The files changed after the preview" },
    { id: "signed-out", label: "The provider is signed out" },
    { id: "running", label: "The task runs" },
    { id: "result", label: "The result and what comes next" },
    { id: "failed", label: "The task did not finish in time" },
    { id: "interrupted", label: "The task was interrupted" },
    { id: "home-folder", label: "Home folder, without a project" },
    { id: "skipped", label: "Skipped, the present buttons" },
    { id: "loading", label: "Loading" },
  ],
});

const PHASE: Record<string, TaskPhase> = {
  preview: "preview",
  "preview-text": "preview",
  "no-read-only": "preview",
  "preview-changed": "preview",
  "signed-out": "preview",
  running: "running",
  result: "result",
  failed: "failed",
  interrupted: "interrupted",
};

const GOAL: Record<string, GoalId> = {
  "preview-text": "work",
  "home-folder": "work",
};

/** A run that starts in the prototype ends after this time. The "running" state itself stays. */
const RUN_MS = 3500;

function FirstRun({ state }: { state: string }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const homeFolder = state === "home-folder";
  const [goal, setGoal] = useState<GoalId | null>(
    state === "goals" ? null : (GOAL[state] ?? "project")
  );
  const [task, setTask] = useState<FirstTask | null>(
    PHASE[state] ? t.tasks[GOAL[state] ?? "project"][0]! : null
  );
  const [phase, setPhase] = useState<TaskPhase>(PHASE[state] ?? "preview");
  const [started, setStarted] = useState(false);
  const [provider, setProvider] = useState<TaskProvider>(
    state === "no-read-only" ? "gemini" : "claude"
  );
  const [signedOut, setSignedOut] = useState(state === "signed-out");
  const [text, setText] = useState(state === "preview-text" ? t.pasted : "");
  const [skipped, setSkipped] = useState(state === "skipped");

  useEffect(() => {
    if (!started || phase !== "running") return;
    const timer = window.setTimeout(() => setPhase("result"), RUN_MS);
    return () => window.clearTimeout(timer);
  }, [started, phase]);

  if (state === "loading") return <FirstRunLoading />;
  if (skipped) {
    return (
      <CatalogEmptyState
        action={
          <>
            <Button type="button" variant="primary">
              {t.startSession}
            </Button>
            <Button type="button" variant="ghost">
              {t.runLoop}
            </Button>
            <Button type="button" variant="ghost">
              {t.alwaysOn}
            </Button>
          </>
        }
        icon={LayoutDashboard}
        support={t.emptyBody}
        title={t.emptyTitle}
      />
    );
  }
  if (task) {
    return (
      <FirstRunTask
        onBack={() => {
          setTask(null);
          setPhase("preview");
        }}
        onPhase={next => {
          setStarted(true);
          setPhase(next);
        }}
        onProvider={setProvider}
        onSignIn={() => setSignedOut(false)}
        onText={setText}
        phase={phase}
        previewChanged={state === "preview-changed"}
        provider={provider}
        signedOut={signedOut}
        task={task}
        text={text}
      />
    );
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <FirstRunGoals
        goal={goal}
        homeFolder={homeFolder}
        onGoal={setGoal}
        onSkip={() => setSkipped(true)}
        onTask={setTask}
      />
    </div>
  );
}

function Home({ state }: { state: string }) {
  return (
    <DraftShell
      app="dashboard"
      glyph={<LayoutDashboard />}
      notifications={0}
      scope={state === "home-folder" ? "Home" : PROJECT}
      sessionBadge={0}
      title="Home"
    >
      <div className="flex h-full min-h-0 flex-col">
        <FirstRun key={state} state={state} />
      </div>
    </DraftShell>
  );
}

export default function FirstRunDraft({ state }: PrototypeProps) {
  return (
    <DraftLanguage>
      <Home state={state} />
    </DraftLanguage>
  );
}
