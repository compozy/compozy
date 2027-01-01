/** The moments of one task, and the two providers of the example. */
import { ClaudeLogo, GeminiLogo } from "@compozy/ui/logos";

import type { FirstTask } from "./copy";

export type TaskPhase = "preview" | "running" | "result" | "failed" | "interrupted";
export type TaskProvider = "claude" | "gemini";

export const PROVIDER = {
  claude: { name: "Claude", model: "Opus 5.6", Logo: ClaudeLogo },
  gemini: { name: "Gemini", model: "3.5 Pro", Logo: GeminiLogo },
} as const;

/** Only Claude can guarantee that the run changes nothing. */
export const isReadOnly = (provider: TaskProvider) => provider === "claude";

/** Every moment without a run or a result shows what the next run reads. */
export const isEditable = (phase: TaskPhase) => phase !== "running" && phase !== "result";

export function canRun({
  task,
  provider,
  signedOut,
  text,
}: {
  task: FirstTask;
  provider: TaskProvider;
  signedOut: boolean;
  text: string;
}): boolean {
  if (signedOut || !isReadOnly(provider)) return false;
  return task.reads === "project" || text.trim() !== "";
}
