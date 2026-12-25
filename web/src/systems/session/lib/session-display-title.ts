import {
  resolveSessionTitle,
  type SessionAgentLabelOf,
  type SessionDisplayIdentity,
} from "@compozy/client-core";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";

export const getUntitledSessionTitle = m.session_status_new_session;

/** The localized session title: `@compozy/client-core` resolves it, untitled reads "New session". */
export function getSessionDisplayTitle(
  session: SessionDisplayIdentity,
  agentLabelOf?: SessionAgentLabelOf,
  locale: Locale = getLocale()
): string {
  return resolveSessionTitle(session, agentLabelOf) ?? getUntitledSessionTitle({}, { locale });
}
