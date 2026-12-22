import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";

/** The built-in persistent profile of the agents. No user can create a profile with this id. */
export const AGENTS_BROWSER_PROFILE = "compozy_agents";

/** The name that the operator reads. The daemon names of the built-in profiles have no translation. */
export function browserProfileName<T extends string | undefined>(
  id: string,
  name: T,
  locale: Locale
) {
  if (id === "default") return m.browser_default({}, { locale });
  return id === AGENTS_BROWSER_PROFILE ? m.browser_agents({}, { locale }) : name;
}
