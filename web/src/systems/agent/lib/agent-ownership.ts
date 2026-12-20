import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import type { AgentPayload } from "../types";

/** An extension-owned definition: read-only here, with its owner named. */
export function isAgentReadOnly(agent: Pick<AgentPayload, "package_owned">) {
  return agent.package_owned === true;
}

export function formatAgentOwner(
  _agent: Pick<AgentPayload, "package_owned">,
  locale: Locale = getLocale()
) {
  return m.agent_an_extension({}, { locale });
}
