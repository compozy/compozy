import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";
import { throwSessionRequestError } from "./session-api-errors";

export async function resumeGlobalMonthlyBudget({
  computerId,
  profile,
}: {
  computerId: ComputerId;
  profile: string;
}) {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/agent-instances/monthly-budget/resume",
    {
      params: { query: { profile } },
    }
  );
  const fallback = m.session_background_month_resume_failed({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, fallback);
  return requireResponseData(data, response, fallback).global_monthly_budget;
}
