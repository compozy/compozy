/** The question, the three goals and the ready tasks of the chosen goal, in one place. */
import {
  ChevronRight,
  ClipboardPaste,
  Compass,
  FileText,
  FolderSearch,
  FolderTree,
  Lightbulb,
  ListChecks,
  ListTodo,
  MessageCircleQuestion,
  MessagesSquare,
  Reply,
} from "@compozy/ui/icons";
import type { ComponentType } from "react";

import { Button, ListingRow, RadioCardGroup, Skeleton } from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { FIRST_RUN_COPY, type FirstTask, type GoalId } from "./copy";

type Glyph = ComponentType<{ className?: string; size?: number }>;

const GOAL_ICON: Record<GoalId, Glyph> = {
  project: FolderSearch,
  work: ListChecks,
  messages: MessagesSquare,
};

const TASK_ICON: Record<string, Glyph> = {
  overview: Compass,
  next: Lightbulb,
  notes: ListTodo,
  plan: ListChecks,
  summary: FileText,
  open: MessageCircleQuestion,
  reply: Reply,
  message: FileText,
  questions: MessageCircleQuestion,
};

const TASKS_ID = "first-run-tasks";

export function FirstRunGoals({
  goal,
  homeFolder,
  onGoal,
  onSkip,
  onTask,
}: {
  goal: GoalId | null;
  /** The person chose the home folder, so no task can read project files. */
  homeFolder: boolean;
  onGoal: (goal: GoalId) => void;
  onSkip: () => void;
  onTask: (task: FirstTask) => void;
}) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const goals: GoalId[] = homeFolder ? ["work", "messages"] : ["project", "work", "messages"];

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-4 pt-6 pb-8 sm:px-6 sm:pt-12">
      <header className="flex items-start gap-4">
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <h1 className="text-display-2xl font-semibold text-balance text-fg-strong">
            {t.question}
          </h1>
          <p className="text-small-body text-pretty text-muted-foreground">{t.intro}</p>
        </div>
        <Button onClick={onSkip} size="sm" type="button" variant="secondary">
          {t.skip}
        </Button>
      </header>

      <RadioCardGroup
        aria-label={t.question}
        className={homeFolder ? "grid gap-3 sm:grid-cols-2" : "grid gap-3 sm:grid-cols-3"}
        iconWellSize="lg"
        onValueChange={next => {
          onGoal(next);
          // On a phone the goals fill the page, so the tasks come into view after the choice.
          requestAnimationFrame(() =>
            document
              .getElementById(TASKS_ID)
              ?.scrollIntoView({ behavior: "smooth", block: "nearest" })
          );
        }}
        options={goals.map(id => ({
          value: id,
          title: t.goals[id].title,
          description: t.goals[id].line,
          icon: GOAL_ICON[id],
          className: "gap-1 px-4 py-3.5",
        }))}
        value={goal}
      />

      {goal ? (
        <section
          aria-label={t.goals[goal].title}
          className="scroll-mb-4 overflow-hidden rounded-lg bg-card shadow-card"
          id={TASKS_ID}
        >
          {t.tasks[goal].map(task => (
            <TaskRow key={task.id} onOpen={() => onTask(task)} task={task} />
          ))}
        </section>
      ) : null}

      {homeFolder ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <p className="min-w-0 text-small-body text-pretty text-muted-foreground">
            {t.homeFolder}
          </p>
          <Button size="sm" type="button" variant="secondary">
            {t.addProject}
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function TaskRow({ task, onOpen }: { task: FirstTask; onOpen: () => void }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const Icon = TASK_ICON[task.id] ?? FileText;
  const Source = task.reads === "project" ? FolderTree : ClipboardPaste;
  return (
    <ListingRow className="py-3.5">
      <ListingRow.Link className="text-start" render={<button onClick={onOpen} type="button" />}>
        <ListingRow.Icon>
          <Icon className="size-4" />
        </ListingRow.Icon>
        <ListingRow.Main>
          <ListingRow.Title className="block">{task.title}</ListingRow.Title>
          <ListingRow.Description className="whitespace-normal text-pretty">
            {task.line}
          </ListingRow.Description>
          <ListingRow.Meta>
            <Source aria-hidden="true" className="size-3" />
            {task.reads === "project" ? t.readsProject : t.readsText}
          </ListingRow.Meta>
        </ListingRow.Main>
      </ListingRow.Link>
      <ListingRow.Trail>
        <ChevronRight aria-hidden="true" className="size-4 text-subtle" />
      </ListingRow.Trail>
    </ListingRow>
  );
}

export function FirstRunLoading() {
  return (
    <div
      aria-busy="true"
      className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-4 pt-6 pb-8 sm:px-6 sm:pt-12"
    >
      <div className="flex flex-col gap-2.5">
        <Skeleton className="h-7 w-4/5 max-w-96" />
        <Skeleton className="h-4 w-full max-w-120" />
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        {[0, 1, 2].map(card => (
          <div
            className="flex flex-col gap-3 rounded-lg bg-card px-4 py-3.5 shadow-card"
            key={card}
          >
            <div className="flex items-center gap-2">
              <Skeleton className="size-7" />
              <Skeleton className="h-4 w-28" />
            </div>
            <Skeleton className="h-3.5 w-36" />
          </div>
        ))}
      </div>
    </div>
  );
}
