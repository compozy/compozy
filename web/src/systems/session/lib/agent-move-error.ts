import type { Locale } from "@compozy/i18n";

import { AgentInstanceApiError } from "@/systems/agent";

import { agentMoveReason } from "./agent-move-copy";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function text(value: unknown): string {
  return typeof value === "string" ? value : "";
}

export function agentMoveErrorCode(error: unknown): string {
  return error instanceof AgentInstanceApiError ? error.code : "";
}

/** The sentence of a refused call, with the name of the other computer when the code has one. */
export function agentMoveErrorText(error: unknown, target: string, locale: Locale): string | null {
  if (error === null || error === undefined) return null;
  const reason = agentMoveReason(agentMoveErrorCode(error), target, locale);
  return reason ?? (error instanceof Error ? error.message : String(error));
}

/** The computer that has the agent now, from a `move_superseded` refusal. */
export function agentMoveErrorOwner(error: unknown): { id: string; name: string } | null {
  if (!(error instanceof AgentInstanceApiError) || error.code !== "move_superseded") return null;
  const body = isRecord(error.body) ? error.body : {};
  const details = isRecord(body.details) ? body.details : body;
  return { id: text(details.owner_computer_id), name: text(details.owner_computer_name) };
}
