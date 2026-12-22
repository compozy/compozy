import { isAgentEventPayload } from "@compozy/client-core";

import type { TranscriptMessagePart } from "@/data/sessions";

import { isToolPart, toolArguments, toolIdentity, toolPartName } from "./tool-identity";
import { isRecord } from "./values";

export type PlanStepState = "done" | "active" | "pending";

export interface PlanStep {
  text: string;
  state: PlanStepState;
}

const STEP_STATE: Readonly<Record<string, PlanStepState>> = {
  completed: "done",
  done: "done",
  in_progress: "active",
  inProgress: "active",
};

const STEP_TEXT_FIELDS = ["content", "subject", "step", "text", "title"];
const PLAN_TOOLS = new Set(["TodoWrite", "compozy__plan_update", "compozy__todo_write"]);

function parseSteps(value: unknown): PlanStep[] | null {
  if (!Array.isArray(value)) return null;
  const steps = value.filter(isRecord).flatMap(item => {
    const text = STEP_TEXT_FIELDS.map(field => item[field]).find(
      field => typeof field === "string" && field.trim() !== ""
    ) as string | undefined;
    if (!text) return [];
    const state = STEP_STATE[String(item.status)] ?? "pending";
    return [{ text: text.trim(), state }];
  });
  return steps.length > 0 ? steps : null;
}

/**
 * The steps of a plan part. An agent sends a plan as an ACP `plan` event, or with its todo tool.
 * Null means that the part is not a plan.
 */
export function planSteps(part: TranscriptMessagePart): PlanStep[] | null {
  if (part.type === "data-compozy-event") {
    if (!isAgentEventPayload(part.data) || part.data.type !== "plan") return null;
    return isRecord(part.data.raw) ? parseSteps(part.data.raw.entries) : null;
  }
  if (!isToolPart(part)) return null;
  if (!PLAN_TOOLS.has(toolIdentity(part)) && !PLAN_TOOLS.has(toolPartName(part))) return null;
  const input = toolArguments(part);
  return parseSteps(input.todos ?? input.plan ?? input.steps ?? input.entries);
}
