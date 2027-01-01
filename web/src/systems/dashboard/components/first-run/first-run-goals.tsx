import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentType, Ref } from "react";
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

import { Button, ListingRow, RadioCardGroup } from "@compozy/ui";

import type { FirstRunGoal } from "../../lib/first-run";
import { firstRunGoalLine, firstTaskLine } from "../../lib/first-run-copy";
import type { FirstTaskGoal, FirstTaskOption } from "../../types";
import { FirstRunHeading } from "./first-run-parts";

type Glyph = ComponentType<{ className?: string; size?: number }>;

const GOAL_ICON: Record<FirstTaskGoal, Glyph> = {
  project: FolderSearch,
  work: ListChecks,
  messages: MessagesSquare,
};

const TASK_ICON = new Map<string, Glyph>([
  ["project-overview", Compass],
  ["project-next-steps", Lightbulb],
  ["project-open-notes", ListTodo],
  ["text-to-plan", ListChecks],
  ["text-open-points", MessageCircleQuestion],
  ["draft-reply", Reply],
  ["unanswered-questions", MessageCircleQuestion],
]);

const TASKS_ID = "home-first-run-tasks";

/** On a phone the goals fill the page, so the tasks come into view after the choice. */
function showTasks(): void {
  requestAnimationFrame(() =>
    document.getElementById(TASKS_ID)?.scrollIntoView({ block: "nearest" })
  );
}

export interface FirstRunGoalsProps {
  goals: readonly FirstRunGoal[];
  goal: FirstRunGoal | null;
  headingRef?: Ref<HTMLHeadingElement>;
  onAddProject?: () => void;
  onGoal: (goal: FirstTaskGoal) => void;
  onSkip: () => void;
  onTask: (task: FirstTaskOption) => void;
}

/** The question, the goals, and the ready tasks of the chosen goal. */
export function FirstRunGoals({
  goals,
  goal,
  headingRef,
  onAddProject,
  onGoal,
  onSkip,
  onTask,
}: FirstRunGoalsProps) {
  const locale = useLocale();
  const question = m.dashboard_first_question({}, { locale });
  const readsFiles = goals.some(item => item.id === "project");

  return (
    <div className="flex flex-col gap-5">
      <header className="flex items-start gap-4">
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <FirstRunHeading ref={headingRef}>{question}</FirstRunHeading>
          <p className="text-small-body text-pretty text-muted-foreground">
            {m.dashboard_first_intro({}, { locale })}
          </p>
        </div>
        <Button
          data-testid="home-first-run-skip"
          onClick={onSkip}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.dashboard_first_skip({}, { locale })}
        </Button>
      </header>

      <RadioCardGroup
        aria-label={question}
        className={readsFiles ? "gap-3 sm:grid-cols-3" : "gap-3 sm:grid-cols-2"}
        iconWellSize="lg"
        onValueChange={next => {
          onGoal(next);
          showTasks();
        }}
        options={goals.map(({ id, title }) => ({
          value: id,
          title,
          description: firstRunGoalLine(id, locale),
          icon: GOAL_ICON[id],
          className: "gap-1 px-4 py-3.5",
        }))}
        value={goal?.id ?? null}
      />

      {goal ? (
        <section
          aria-label={goal.title}
          className="scroll-mb-4 overflow-hidden rounded-lg bg-card shadow-card"
          id={TASKS_ID}
        >
          {goal.tasks.map(task => (
            <FirstTaskRow key={task.id} onOpen={() => onTask(task)} task={task} />
          ))}
        </section>
      ) : null}

      {readsFiles ? null : <NoProjectFiles onAddProject={onAddProject} />}
    </div>
  );
}

function NoProjectFiles({ onAddProject }: { onAddProject?: () => void }) {
  const locale = useLocale();
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
      <p className="min-w-0 flex-1 basis-72 text-small-body text-pretty text-muted-foreground">
        {m.dashboard_first_no_files({}, { locale })}
      </p>
      {onAddProject ? (
        <Button onClick={onAddProject} size="sm" type="button" variant="secondary">
          {m.dashboard_first_add_project({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function FirstTaskRow({ task, onOpen }: { task: FirstTaskOption; onOpen: () => void }) {
  const locale = useLocale();
  const Icon = TASK_ICON.get(task.id) ?? FileText;
  const pasted = task.input === "text";
  const Source = pasted ? ClipboardPaste : FolderTree;
  const line = firstTaskLine(task.id, locale);
  return (
    <ListingRow className="py-3.5">
      <ListingRow.Link className="text-start" render={<button onClick={onOpen} type="button" />}>
        <ListingRow.Icon>
          <Icon className="size-4" />
        </ListingRow.Icon>
        <ListingRow.Main>
          <ListingRow.Title className="block">{task.title}</ListingRow.Title>
          {line ? (
            <ListingRow.Description className="whitespace-normal text-pretty">
              {line}
            </ListingRow.Description>
          ) : null}
          <ListingRow.Meta>
            <Source aria-hidden="true" className="size-3" />
            {pasted
              ? m.dashboard_first_reads_text({}, { locale })
              : m.dashboard_first_reads_project({}, { locale })}
          </ListingRow.Meta>
        </ListingRow.Main>
      </ListingRow.Link>
      <ListingRow.Trail>
        <ChevronRight aria-hidden="true" className="size-4 text-subtle" />
      </ListingRow.Trail>
    </ListingRow>
  );
}
