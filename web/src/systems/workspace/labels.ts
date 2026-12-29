import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";

export { destinationCopy } from "./lib/workspace-scope-copy";

/** Spoken and tooltip form of a workspace's working-session count. */
export function workspaceWorkingLabel(count: number, locale: Locale = getLocale()): string {
  return count === 1
    ? m.workspace_working_one({}, { locale })
    : m.workspace_working_many({ count: count }, { locale });
}
