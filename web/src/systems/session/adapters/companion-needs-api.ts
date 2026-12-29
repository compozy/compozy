import type { components } from "@compozy/client";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import { SessionApiError } from "./session-api-errors";

export interface NeedsRef {
  id: string;
  profile_name: string;
  computerId: ComputerId;
}
export type SuspiciousItem = components["schemas"]["SuspiciousContentItem"];
export type ContentDecision = components["schemas"]["SuspiciousContentReleaseRequest"]["decision"];

export async function fetchCompanionHeld(ref: NeedsRef, signal: AbortSignal) {
  const { data, error, response } = await apiClientFor(ref.computerId).GET("/api/tools/approvals", {
    params: { query: { profile: ref.profile_name, instance_id: ref.id, state: "pending" } },
    signal,
  });
  const fallback = m.session_background_needs_partial({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw new SessionApiError(fallback, response.status);
  return requireResponseData(data, response, fallback).approvals;
}

export async function fetchSuspicious(ref: NeedsRef, signal: AbortSignal) {
  const { data, error, response } = await apiClientFor(ref.computerId).GET(
    "/api/agent-instances/{id}/suspicious-content",
    {
      params: { path: { id: ref.id }, query: { profile: ref.profile_name } },
      signal,
    }
  );
  const fallback = m.session_background_needs_partial({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw new SessionApiError(fallback, response.status);
  return requireResponseData(data, response, fallback).items;
}

export async function decideSuspicious(ref: NeedsRef, itemId: string, decision: ContentDecision) {
  const { data, error, response } = await apiClientFor(ref.computerId).POST(
    "/api/agent-instances/{id}/suspicious-content/{item_id}/release",
    {
      params: { path: { id: ref.id, item_id: itemId }, query: { profile: ref.profile_name } },
      body: { decision },
    }
  );
  const fallback = m.session_background_needs_failed({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw new SessionApiError(fallback, response.status);
  return requireResponseData(data, response, fallback).item;
}
