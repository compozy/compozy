import * as m from "@compozy/i18n/messages/transcript_status";
import { daemonFetch } from "@/lib/api-client";

import type { SessionGoalCommandResult } from "../types";

interface GoalAwareFetchOptions {
  fetch?: typeof globalThis.fetch;
  onRequest?: () => void;
  onResult: (result: SessionGoalCommandResult, requestText: string | null) => void;
}

type GoalCommandFailureReason = Exclude<SessionGoalCommandResult["reason_code"], null>;

const GOAL_COMMAND_FAILURE_GUIDANCE = {
  get goal_wait_deferred() {
    return m.transcript_status_goal_wait_deferred();
  },
  get goal_wait_timeout() {
    return m.transcript_status_goal_wait_timeout();
  },
  get goal_wait_unavailable() {
    return m.transcript_status_goal_wait_unavailable();
  },
  get goal_on_instance_main() {
    return m.transcript_status_goal_on_instance_main();
  },
  get goal_not_active() {
    return m.transcript_status_goal_not_active();
  },
  get goal_replace_required() {
    return m.transcript_status_goal_replace_required();
  },
  get goal_replace_stale() {
    return m.transcript_status_goal_replace_stale();
  },
  get goal_judge_unavailable() {
    return m.transcript_status_goal_judge_unavailable();
  },
  get goal_objective_required() {
    return m.transcript_status_goal_objective_required();
  },
  get goal_objective_too_large() {
    return m.transcript_status_goal_objective_too_large();
  },
  get goal_contract_clause_empty() {
    return m.transcript_status_goal_contract_clause_empty();
  },
  get goal_command_invalid() {
    return m.transcript_status_goal_command_invalid();
  },
  get goal_draft_requires_idle() {
    return m.transcript_status_goal_draft_requires_idle();
  },
  get goal_evidence_too_large() {
    return m.transcript_status_goal_evidence_too_large();
  },
  get goal_report_conflict() {
    return m.transcript_status_goal_report_conflict();
  },
  get goal_session_busy_queue_full() {
    return m.transcript_status_goal_session_busy_queue_full();
  },
  get goal_turn_filter_invalid() {
    return m.transcript_status_goal_turn_filter_invalid();
  },
  get goal_judge_broken() {
    return m.transcript_status_goal_judge_broken();
  },
  get goal_judge_outcome_invalid() {
    return m.transcript_status_goal_judge_outcome_invalid();
  },
  get goal_action_control_invalid() {
    return m.transcript_status_goal_action_control_invalid();
  },
  get goal_stop_reason_invalid() {
    return m.transcript_status_goal_stop_reason_invalid();
  },
  get goal_prompt_request_failed() {
    return m.transcript_status_goal_prompt_request_failed();
  },
  get goal_agent_refused() {
    return m.transcript_status_goal_agent_refused();
  },
  get goal_compaction_cancelled() {
    return m.transcript_status_goal_compaction_cancelled();
  },
  get goal_recovery_ambiguous() {
    return m.transcript_status_goal_recovery_ambiguous();
  },
  get goal_control_revoked_in_flight() {
    return m.transcript_status_goal_control_revoked_in_flight();
  },
  get goal_reseed_confirmation_required() {
    return m.transcript_status_goal_reseed_confirmation_required();
  },
  get goal_presubmit_retries_exhausted() {
    return m.transcript_status_goal_presubmit_retries_exhausted();
  },
  get goal_budget_fenced() {
    return m.transcript_status_goal_budget_fenced();
  },
  get goal_origin_invalid() {
    return m.transcript_status_goal_origin_invalid();
  },
  get goal_origin_workspace_mismatch() {
    return m.transcript_status_goal_origin_workspace_mismatch();
  },
  get goal_origin_profile_unavailable() {
    return m.transcript_status_goal_origin_profile_unavailable();
  },
  get goal_control_stale() {
    return m.transcript_status_goal_control_stale();
  },
  get goal_prompt_fenced() {
    return m.transcript_status_goal_prompt_fenced();
  },
  get session_creation_identity_mismatch() {
    return m.transcript_status_session_creation_identity_mismatch();
  },
  get continuous_binding_mismatch() {
    return m.transcript_status_continuous_binding_mismatch();
  },
  get goal_runtime_invalid() {
    return m.transcript_status_goal_runtime_invalid();
  },
  get goal_caller_unauthorized() {
    return m.transcript_status_goal_caller_unauthorized();
  },
} satisfies Record<GoalCommandFailureReason, string>;

function isGoalCommandFailureReason(value: unknown): value is GoalCommandFailureReason {
  return typeof value === "string" && Object.hasOwn(GOAL_COMMAND_FAILURE_GUIDANCE, value);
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

function isGoalCommandResult(value: unknown): value is SessionGoalCommandResult {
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

export function describeGoalCommandFailure(reasonCode: unknown): string | null {
  if (isGoalCommandFailureReason(reasonCode)) {
    return GOAL_COMMAND_FAILURE_GUIDANCE[reasonCode];
  }
  return null;
}

export function isGoalCommandFailureGuidance(message: string): boolean {
  return Object.values(GOAL_COMMAND_FAILURE_GUIDANCE).some(guidance => guidance === message);
}

function goalCommandFailureMessage(reasonCode: unknown): string {
  return (
    describeGoalCommandFailure(reasonCode) ??
    m.transcript_status_goal_command_failed_refresh_goal_status_then_retry()
  );
}

export function createGoalAwareFetch({
  fetch = daemonFetch,
  onRequest,
  onResult,
}: GoalAwareFetchOptions): typeof globalThis.fetch {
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
      return new Response(goalCommandFailureMessage(result.reason_code), {
        status: response.status,
        statusText: response.statusText,
        headers: { "content-type": "text/plain; charset=utf-8" },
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
