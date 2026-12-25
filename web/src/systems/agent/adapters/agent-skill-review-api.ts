import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import type { ComputerId } from "@/lib/computer-scope";
import {
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import { errorText } from "@/lib/daemon-error-message";

import type { AgentSkillReviewPayload } from "../types";

/** A refused review call, with the daemon's stable code such as `skill_review_stale`. */
export class AgentSkillReviewApiError extends Error {
  readonly status: number;
  readonly code: string;
  /** Why a revert was refused (`superseded`, `changed_on_disk`, ...); empty for other refusals. */
  readonly reason: string;
  /** The daemon's own text, which names the operation of an install conflict. */
  readonly detail: string;

  constructor(message: string, status: number, code = "", reason = "", detail = message) {
    super(message);
    this.name = "AgentSkillReviewApiError";
    this.status = status;
    this.code = code;
    this.reason = reason;
    this.detail = detail;
  }
}

function errorReason(error: unknown) {
  const reason = error && typeof error === "object" ? Reflect.get(error, "reason") : undefined;
  return typeof reason === "string" ? reason : "";
}

/** Which review, and the profile that owns its instance: the route refuses any other. */
export interface AgentSkillReviewRef {
  id: string;
  profile?: string;
  computerId?: ComputerId;
}

function profileQuery(profile?: string) {
  return profile ? { profile } : {};
}

function failure(fallback: string, response: Response, error: unknown) {
  return new AgentSkillReviewApiError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    apiErrorCode(error) ?? "",
    errorReason(error),
    errorText(error, "error")
  );
}

/** One review with its exact contents. */
export async function fetchAgentSkillReview(
  ref: AgentSkillReviewRef,
  signal?: AbortSignal
): Promise<AgentSkillReviewPayload> {
  const { data, error, response } = await apiClientFor(ref.computerId).GET(
    "/api/agent-skill-reviews/{id}",
    {
      params: { path: { id: ref.id }, query: profileQuery(ref.profile) },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw failure(
      m.agent_failed_to_fetch_the_skill_review({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_failed_to_fetch_the_skill_review({}, { locale: getLocale() })
  ).review;
}

export type AgentSkillReviewDecision = "approve" | "reject" | "revert";

const DECISION_FALLBACK = (locale: Locale): Record<AgentSkillReviewDecision, string> => ({
  get approve() {
    return m.agent_failed_to_approve({}, { locale });
  },
  get reject() {
    return m.agent_failed_to_reject({}, { locale });
  },
  get revert() {
    return m.agent_failed_to_revert({}, { locale });
  },
});

/** Approves, rejects or reverts the exact contents the operator read, named by their digest. */
export async function decideAgentSkillReview(
  ref: AgentSkillReviewRef,
  decision: AgentSkillReviewDecision,
  digest: string
): Promise<AgentSkillReviewPayload> {
  const options = {
    params: { path: { id: ref.id }, query: profileQuery(ref.profile) },
    body: { digest },
  };
  const { data, error, response } =
    decision === "approve"
      ? await apiClientFor(ref.computerId).POST("/api/agent-skill-reviews/{id}/approve", options)
      : decision === "revert"
        ? await apiClientFor(ref.computerId).POST("/api/agent-skill-reviews/{id}/revert", options)
        : await apiClientFor(ref.computerId).POST("/api/agent-skill-reviews/{id}/reject", options);
  const fallback = DECISION_FALLBACK(getLocale())[decision];
  if (apiRequestFailed(response, error)) throw failure(fallback, response, error);
  return requireResponseData(data, response, fallback).review;
}

/**
 * The reviewed digest still matches but CompozyOS can't install the draft (its bytes, name or file
 * paths fail verification). Only rejection settles it.
 */
export function isSkillReviewInvalid(error: unknown) {
  return error instanceof AgentSkillReviewApiError && error.code === "skill_review_invalid";
}

/** The contents changed after the operator read them, so the decision did not apply. */
export function isSkillReviewStale(error: unknown) {
  return error instanceof AgentSkillReviewApiError && error.code === "skill_review_stale";
}

/**
 * The skill changed while CompozyOS was replacing it, so both versions are kept until the operator
 * resolves the conflict. Returns the conflicted operation ID named by the refusal; null otherwise.
 */
export function skillInstallConflictOp(error: unknown) {
  if (!(error instanceof AgentSkillReviewApiError) || error.code !== "skill_install_conflict") {
    return null;
  }
  return /\(op ([^)\s]+)\)/.exec(error.detail)?.[1] ?? "";
}

/** The installed skill changed after an edit was proposed: Approve can never apply, Reject still can. */
export function isSkillReviewBaseStale(error: unknown) {
  return error instanceof AgentSkillReviewApiError && error.code === "skill_review_base_stale";
}

/** A newer change or an edit on disk means this approval can't be reverted any more. */
export function isSkillReviewRevertConflict(error: unknown) {
  return error instanceof AgentSkillReviewApiError && error.code === "skill_review_revert_conflict";
}
