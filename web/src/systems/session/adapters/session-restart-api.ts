import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { apiClientFor, apiErrorCode, apiRequestFailed, type ComputerId } from "@/lib/api-client";

import { throwSessionRequestError } from "./session-api-errors";

/**
 * What the daemon did with a request to continue. `settled` is not a failure: another client, the
 * daemon or a new message continued the work first. `refused` has a public restart reason.
 */
export type ContinueInterruptedResult =
  | { status: "continuing" }
  | { status: "settled" }
  | { status: "refused"; reason: string | undefined };

const SETTLED_CODES: ReadonlySet<string | undefined> = new Set([
  "nothing_interrupted",
  "stale_interruption",
]);

function refusalReason(error: unknown): string | undefined {
  return typeof error === "object" &&
    error !== null &&
    "reason" in error &&
    typeof error.reason === "string"
    ? error.reason
    : undefined;
}

/** Continues the turn that a restart stopped. The id makes sure that it is still the same turn. */
export async function continueInterruptedSession(
  id: string,
  interruptionId: string,
  profile: string | undefined,
  computerId?: ComputerId
): Promise<ContinueInterruptedResult> {
  const { error, response } = await apiClientFor(computerId).POST(
    "/api/sessions/{session_id}/continue-interrupted",
    {
      params: { path: { session_id: id }, query: profile ? { profile } : {} },
      body: { interruption_id: interruptionId },
    }
  );
  if (!apiRequestFailed(response, error)) return { status: "continuing" };
  const code = apiErrorCode(error);
  if (response.status === 409 && SETTLED_CODES.has(code)) return { status: "settled" };
  if (response.status === 409 && code === "continue_refused")
    return { status: "refused", reason: refusalReason(error) };
  return throwSessionRequestError(
    response,
    error,
    m.transcript_restart_continue_failed({}, { locale: getLocale() }),
    id
  );
}
