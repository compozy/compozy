import type { FirstTaskCatalog, FirstTaskGoal, FirstTaskOption, FirstTaskRun } from "../types";

/** The daemon refuses a longer text. */
export const FIRST_TASK_TEXT_LIMIT = 20_000;

/** One moment of a task on screen. Each ended moment without a result can start again. */
export type FirstTaskPhase = "preview" | FirstTaskRun["state"];

const GOALS: readonly FirstTaskGoal[] = ["project", "work", "messages"];

export interface FirstRunGoal {
  id: FirstTaskGoal;
  title: string;
  tasks: FirstTaskOption[];
}

/** The goals that have tasks here. Without project files, the project goal is absent. */
export function firstRunGoals(tasks: readonly FirstTaskOption[]): FirstRunGoal[] {
  return GOALS.flatMap(id => {
    const own = tasks.filter(task => task.goal === id);
    const first = own[0];
    return first ? [{ id, title: first.goal_title, tasks: own }] : [];
  });
}

/** The person can read and change what the next run uses. */
export function isFirstTaskEditable(phase: FirstTaskPhase): boolean {
  return phase !== "running" && phase !== "done";
}

/** Why the task on screen cannot start, or null when the person can confirm it. */
export function firstTaskBlock({
  catalog,
  option,
  signedOut,
  text,
}: {
  catalog: FirstTaskCatalog;
  option: FirstTaskOption;
  signedOut: boolean;
  text: string;
}): "read_only" | "signed_out" | "unavailable" | "text" | null {
  if (!catalog.read_only_supported) return "read_only";
  if (signedOut) return "signed_out";
  if (option.preview_id === "") return "unavailable";
  return option.input === "text" && text.trim() === "" ? "text" : null;
}

/** The files that entered the list after the person opened the task. */
export function newFirstTaskReads(
  reads: readonly string[],
  previous: readonly string[] | null
): ReadonlySet<string> {
  if (previous === null) return new Set();
  const seen = new Set(previous);
  return new Set(reads.filter(path => !seen.has(path)));
}
