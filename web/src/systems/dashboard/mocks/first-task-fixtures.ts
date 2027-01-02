import type { FirstTaskCatalog, FirstTaskOption, FirstTaskRun } from "../types";

const READS = ["README.md", "src/main.ts"];
const PASTED_TEXT = ["Pasted text only"];

function projectTask(id: string, title: string): FirstTaskOption {
  return {
    id,
    title,
    goal: "project",
    goal_title: "Understand a project",
    input: "none",
    reads: READS,
    preview_id: `preview-${id}`,
  };
}

function textTask(
  goal: "work" | "messages",
  goalTitle: string,
  id: string,
  title: string
): FirstTaskOption {
  return {
    id,
    title,
    goal,
    goal_title: goalTitle,
    input: "text",
    reads: PASTED_TEXT,
    preview_id: `preview-${id}`,
  };
}

export const firstProjectTaskFixtures: FirstTaskOption[] = [
  projectTask("project-overview", "Project overview"),
  projectTask("project-next-steps", "Next steps"),
  projectTask("project-open-notes", "Open notes in the code"),
];

/** The tasks that stay without a project. */
export const firstTextTaskFixtures: FirstTaskOption[] = [
  textTask("work", "Organize my work", "text-to-plan", "Turn text into a plan"),
  textTask("work", "Organize my work", "text-to-summary", "Summarize text"),
  textTask("work", "Organize my work", "text-open-points", "List open points"),
  textTask("messages", "Follow messages", "draft-reply", "Draft a reply"),
  textTask("messages", "Follow messages", "summarize-message", "Summarize a message"),
  textTask("messages", "Follow messages", "unanswered-questions", "List unanswered questions"),
];

export function makeFirstTaskCatalog(overrides: Partial<FirstTaskCatalog> = {}): FirstTaskCatalog {
  return {
    workspace: "ws-first",
    provider: "claude",
    model: "claude-sonnet-5",
    read_only_supported: true,
    alternate_providers: [],
    credit_notice: "This run uses your provider credits. It cannot change your files.",
    file_bytes: 4096,
    tasks: [...firstProjectTaskFixtures, ...firstTextTaskFixtures],
    ...overrides,
  };
}

export function makeFirstTaskRun(overrides: Partial<FirstTaskRun> = {}): FirstTaskRun {
  return {
    id: "first-run-1",
    task_id: "project-overview",
    profile_id: "prof-default",
    workspace_id: "ws-first",
    provider: "claude",
    model: "claude-sonnet-5",
    reads: READS,
    state: "running",
    ...overrides,
  };
}

export const FIRST_TASK_RESULT = [
  "## Launch site",
  "",
  "This project builds one page for the launch and a form for the waiting list.",
  "",
  "- `README.md` explains how to start it.",
  "- `src/main.ts` connects the form to the list.",
].join("\n");
