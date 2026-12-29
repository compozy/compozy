import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";

import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { SessionMessageItem } from "../types";
import { throwSessionRequestError } from "./session-api-errors";

/** The largest page that a daemon gives. */
const PAGE_MESSAGES = 500;

/**
 * The messages that the sessions of one computer received since a time, the oldest first. Null when
 * the version of the computer does not have this list.
 */
export async function fetchSessionMessages(
  since: Date,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionMessageItem[] | null> {
  const messages: SessionMessageItem[] = [];
  let cursor: string | undefined;
  do {
    const { data, error, response } = await apiClientFor(computerId).GET("/api/sessions/messages", {
      params: {
        query: {
          all_workspaces: true,
          all_profiles: true,
          since: since.toISOString(),
          limit: PAGE_MESSAGES,
          ...(cursor ? { cursor } : {}),
        },
      },
      signal,
    });
    // An older daemon looks for a session with the ID "messages".
    if (response.status === 404) return null;
    const failure = m.session_api_failed_to_fetch_session_messages({}, { locale: getLocale() });
    if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, failure);
    const page = requireResponseData(data, response, failure);
    messages.push(...page.messages);
    cursor = page.next_cursor || undefined;
  } while (cursor);
  return messages;
}
