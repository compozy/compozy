import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
import { daemonFetch } from "@/lib/api-client";

import type { SessionGoalCommandResult } from "../types";

interface GoalAwareFetchOptions {
  fetch?: typeof globalThis.fetch;
  onRequest?: () => void;
  onResult: (result: SessionGoalCommandResult, requestText: string | null) => void;
}

type GoalCommandFailureReason = Exclude<SessionGoalCommandResult["reason_code"], null>;

const GOAL_COMMAND_FAILURE_GUIDANCE = (locale: Locale) =>
  ({
    get goal_wait_deferred() {
      return m.transcript_status_goal_wait_deferred({}, { locale });
    },
    get goal_wait_timeout() {
      return m.transcript_status_goal_wait_timeout({}, { locale });
    },
    get goal_wait_unavailable() {
      return m.transcript_status_goal_wait_unavailable({}, { locale });
    },
    get goal_request_conflict() {
      return m.transcript_status_goal_request_conflict({}, { locale });
    },
    get instance_paused() {
      return m.transcript_status_instance_paused({}, { locale });
    },
    get instance_budget_exhausted() {
      return m.transcript_status_instance_budget_exhausted({}, { locale });
    },
    get goal_on_instance_main() {
      return m.transcript_status_goal_on_instance_main({}, { locale });
    },
    get goal_not_active() {
      return m.transcript_status_goal_not_active({}, { locale });
    },
    get goal_replace_required() {
      return m.transcript_status_goal_replace_required({}, { locale });
    },
    get goal_replace_stale() {
      return m.transcript_status_goal_replace_stale({}, { locale });
    },
    get goal_judge_unavailable() {
      return m.transcript_status_goal_judge_unavailable({}, { locale });
    },
    get goal_objective_required() {
      return m.transcript_status_goal_objective_required({}, { locale });
    },
    get goal_objective_too_large() {
      return m.transcript_status_goal_objective_too_large({}, { locale });
    },
    get goal_contract_clause_empty() {
      return m.transcript_status_goal_contract_clause_empty({}, { locale });
    },
    get goal_command_invalid() {
      return m.transcript_status_goal_command_invalid({}, { locale });
    },
    get goal_draft_requires_idle() {
      return m.transcript_status_goal_draft_requires_idle({}, { locale });
    },
    get goal_evidence_too_large() {
      return m.transcript_status_goal_evidence_too_large({}, { locale });
    },
    get goal_report_conflict() {
      return m.transcript_status_goal_report_conflict({}, { locale });
    },
    get goal_session_busy_queue_full() {
      return m.transcript_status_goal_session_busy_queue_full({}, { locale });
    },
    get goal_turn_filter_invalid() {
      return m.transcript_status_goal_turn_filter_invalid({}, { locale });
    },
    get goal_judge_broken() {
      return m.transcript_status_goal_judge_broken({}, { locale });
    },
    get goal_judge_outcome_invalid() {
      return m.transcript_status_goal_judge_outcome_invalid({}, { locale });
    },
    get goal_action_control_invalid() {
      return m.transcript_status_goal_action_control_invalid({}, { locale });
    },
    get goal_stop_reason_invalid() {
      return m.transcript_status_goal_stop_reason_invalid({}, { locale });
    },
    get goal_prompt_request_failed() {
      return m.transcript_status_goal_prompt_request_failed({}, { locale });
    },
    get goal_agent_refused() {
      return m.transcript_status_goal_agent_refused({}, { locale });
    },
    get goal_compaction_cancelled() {
      return m.transcript_status_goal_compaction_cancelled({}, { locale });
    },
    get goal_recovery_ambiguous() {
      return m.transcript_status_goal_recovery_ambiguous({}, { locale });
    },
    get goal_control_revoked_in_flight() {
      return m.transcript_status_goal_control_revoked_in_flight({}, { locale });
    },
    get goal_reseed_confirmation_required() {
      return m.transcript_status_goal_reseed_confirmation_required({}, { locale });
    },
    get goal_presubmit_retries_exhausted() {
      return m.transcript_status_goal_presubmit_retries_exhausted({}, { locale });
    },
    get goal_budget_fenced() {
      return m.transcript_status_goal_budget_fenced({}, { locale });
    },
    get goal_origin_invalid() {
      return m.transcript_status_goal_origin_invalid({}, { locale });
    },
    get goal_origin_workspace_mismatch() {
      return m.transcript_status_goal_origin_workspace_mismatch({}, { locale });
    },
    get goal_origin_profile_unavailable() {
      return m.transcript_status_goal_origin_profile_unavailable({}, { locale });
    },
    get goal_control_stale() {
      return m.transcript_status_goal_control_stale({}, { locale });
    },
    get goal_prompt_fenced() {
      return m.transcript_status_goal_prompt_fenced({}, { locale });
    },
    get session_creation_identity_mismatch() {
      return m.transcript_status_session_creation_identity_mismatch({}, { locale });
    },
    get continuous_binding_mismatch() {
      return m.transcript_status_continuous_binding_mismatch({}, { locale });
    },
    get goal_runtime_invalid() {
      return m.transcript_status_goal_runtime_invalid({}, { locale });
    },
    get goal_caller_unauthorized() {
      return m.transcript_status_goal_caller_unauthorized({}, { locale });
    },
  }) satisfies Record<GoalCommandFailureReason, string>;

function isGoalCommandFailureReason(
  value: unknown,
  locale: Locale
): value is GoalCommandFailureReason {
  return typeof value === "string" && Object.hasOwn(GOAL_COMMAND_FAILURE_GUIDANCE(locale), value);
}

function requestText(init?: RequestInit): string | null {
  if (typeof init?.body !== "string") return null;
  try {
    const body: unknown = JSON.parse(init.body);
    if (typeof body !== "object" || body === null) return null;
    if (!("messages" in body) || !Array.isArray(body.messages)) return null;
    const last = body.messages.at(-1);
    if (
      typeof last !== "object" ||
      last === null ||
      !("parts" in last) ||
      !Array.isArray(last.parts)
    ) {
      return null;
    }
    return (
      (last.parts as unknown[])
        .filter(
          (part): part is Record<string, unknown> =>
            typeof part === "object" && part !== null && "type" in part && part.type === "text"
        )
        .map(part => (typeof part.text === "string" ? part.text : ""))
        .join("\n")
        .trim() || null
    );
  } catch {
    return null;
  }
}

function withCanonicalPromptMessage(
  init: RequestInit | undefined,
  submittedText: string | null
): RequestInit | undefined {
  if (submittedText === null || typeof init?.body !== "string") return init;
  try {
    const body: unknown = JSON.parse(init.body);
    if (typeof body !== "object" || body === null || Array.isArray(body)) return init;
    return {
      ...init,
      body: JSON.stringify({ ...body, message: submittedText }),
    };
  } catch {
    return init;
  }
}

function isJsonContentType(value: string | null): boolean {
  return value?.toLowerCase().includes("json") ?? false;
}

export function isGoalCommandResult(value: unknown): value is SessionGoalCommandResult {
  return (
    typeof value === "object" &&
    value !== null &&
    "outcome" in value &&
    typeof value.outcome === "string"
  );
}

function promptResult(value: unknown): Record<string, unknown> | null {
  if (typeof value !== "object" || value === null || !("prompt" in value)) return null;
  const prompt = value.prompt;
  return typeof prompt === "object" && prompt !== null ? (prompt as Record<string, unknown>) : null;
}

function isPromptReplay(value: Record<string, unknown>): boolean {
  return value.replayed === true;
}

function goalResult(value: Record<string, unknown>): SessionGoalCommandResult | null {
  return isGoalCommandResult(value.goal) ? value.goal : null;
}

function completionBody(messageId: string): string {
  return [
    `data: ${JSON.stringify({ type: "start", messageId })}\n\n`,
    `data: ${JSON.stringify({ type: "finish", finishReason: "stop" })}\n\n`,
  ].join("");
}

export function describeGoalCommandFailure(reasonCode: unknown, locale: Locale): string | null {
  if (isGoalCommandFailureReason(reasonCode, locale)) {
    return GOAL_COMMAND_FAILURE_GUIDANCE(locale)[reasonCode];
  }
  return null;
}

// The chat SDK stores only Error.message on an incomplete assistant turn.
export const GOAL_FAILURE_HEADER = "X-Compozy-Goal-Failure";
export const GOAL_FAILURE_MARKER = "compozy:goal-command-failed";

export class GoalCommandFailure extends Error {
  constructor(readonly guidance: string) {
    super(GOAL_FAILURE_MARKER);
  }
}

export function goalCommandFailureMessage(reasonCode: unknown, locale: Locale): string {
  return (
    describeGoalCommandFailure(reasonCode, locale) ??
    m.transcript_status_goal_command_failed_refresh_goal_status_then_retry({}, { locale })
  );
}

export function createGoalAwareFetch(
  { fetch = daemonFetch, onRequest, onResult }: GoalAwareFetchOptions,
  locale: Locale = getLocale()
): typeof globalThis.fetch {
  let sequence = 0;
  return async (input, init) => {
    onRequest?.();
    const submittedText = requestText(init);
    const response = await fetch(input, withCanonicalPromptMessage(init, submittedText));
    // A 504 has no Goal envelope. Let prompt recovery handle the error body and its deadline.
    if (response.status === 504 || !isJsonContentType(response.headers.get("content-type"))) {
      return response;
    }

    let payload: unknown;
    try {
      payload = await response.clone().json();
    } catch {
      return response;
    }
    const prompt = promptResult(payload);
    const result = prompt ? goalResult(prompt) : null;
    if (prompt && isPromptReplay(prompt) && response.ok) {
      if (result) {
        onResult(result, submittedText);
      }
      const newTurnID = prompt.new_turn_id;
      const messageId =
        typeof newTurnID === "string" && newTurnID.trim().length > 0
          ? newTurnID
          : `synthetic-replay-turn-${sequence}`;
      sequence += 1;
      return new Response(completionBody(messageId), {
        status: response.status,
        statusText: response.statusText,
        headers: { "content-type": "text/event-stream" },
      });
    }

    // `/side <question>` that reached the prompt route (the composer normally routes it first):
    // the daemon opened a side chat and this session received nothing, so the turn ends empty.
    if (prompt && response.ok && prompt.status === "side_opened") {
      sequence += 1;
      return new Response(completionBody(`side-opened-${sequence}`), {
        status: response.status,
        statusText: response.statusText,
        headers: { "content-type": "text/event-stream" },
      });
    }

    if (!result) {
      return response;
    }

    onResult(result, submittedText);
    if (!response.ok) {
      return new Response(goalCommandFailureMessage(result.reason_code, locale), {
        status: response.status,
        statusText: response.statusText,
        headers: { "content-type": "text/plain; charset=utf-8", [GOAL_FAILURE_HEADER]: "1" },
      });
    }

    sequence += 1;
    return new Response(completionBody(`goal-command-${sequence}`), {
      status: response.status,
      statusText: response.statusText,
      headers: { "content-type": "text/event-stream" },
    });
  };
}
