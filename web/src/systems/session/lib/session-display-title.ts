import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
interface SessionDisplayIdentity {
  id: string;
  name?: string | null;
  agent_name?: string | null;
  /** Why the daemon created the session; absent reads as operator-created. */
  type?: string | null;
  /** The always-on agent instance that owns the session. */
  instance_id?: string | null;
}

/** The agent's display label (`display_name`, else the humanized slug) for a catalog-known name. */
export type SessionAgentLabelOf = (agentName: string) => string | null | undefined;

export const getUntitledSessionTitle = m.session_status_new_session;

/**
 * An operator's untitled session reads as "New session" until it earns a title. A session an
 * automation, an always-on agent, or another agent started keeps its origin name instead,
 * even when that name is the agent's, so the operator can tell who created it. The origin
 * name is the agent's display label when `agentLabelOf` knows it, else the raw agent name.
 */
export function getSessionDisplayTitle(
  session: SessionDisplayIdentity,
  agentLabelOf?: SessionAgentLabelOf,
  locale: Locale = getLocale()
): string {
  const persistedName = session.name?.trim();
  const agentName = session.agent_name?.trim();
  const named = persistedName && persistedName !== session.id ? persistedName : "";
  if (!hasNonOperatorOrigin(session)) {
    return named && named !== agentName ? named : getUntitledSessionTitle({}, { locale });
  }
  if (named) return named;
  if (!agentName) return getUntitledSessionTitle({}, { locale });
  return agentLabelOf?.(agentName)?.trim() || agentName;
}

/** Whether the title falls back to the agent, so only those reads need the agent catalog. */
export function sessionTitleNamesAgent(session: SessionDisplayIdentity): boolean {
  const persistedName = session.name?.trim();
  const named = persistedName && persistedName !== session.id;
  return hasNonOperatorOrigin(session) && !named && Boolean(session.agent_name?.trim());
}

function hasNonOperatorOrigin(session: SessionDisplayIdentity): boolean {
  if (session.instance_id?.trim()) return true;
  const type = session.type?.trim();
  return Boolean(type) && type !== "user";
}
