import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { AGENT_PLACE_LATER } from "./agent-create-draft";
import { GLOBAL_SCOPE } from "./agent-instance";

/** What Where it works calls a place: User, Decide later, or the project's name. */
export function agentPlaceLabel(
  place: string,
  workspaces: ReadonlyArray<{ id: string; name: string }>,
  locale: Locale = getLocale()
) {
  if (place === GLOBAL_SCOPE) return m.agent_user({}, { locale });
  if (place === AGENT_PLACE_LATER) return m.agent_decide_later({}, { locale });
  return workspaces.find(workspace => workspace.id === place)?.name ?? place;
}
