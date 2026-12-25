import type { Locale } from "@compozy/i18n";
import type { ReactNode } from "react";

import { emptyForScope } from "@/systems/profiles";

import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import { sessionListShelfNoun } from "../../lib/session-list-shelf";
import { SessionListNoMatch } from "./session-list-search";

/**
 * The list has no rows because its read failed, so nobody knows if it is empty. The status band says
 * so and has the retry. A grouped list says it in the group that failed.
 */
export function sessionListReadFailed(view: SessionListViewModel): boolean {
  return (
    !view.partitions &&
    !view.labelView?.groupBy &&
    view.catalog?.failed === true &&
    view.catalog.sessions.length === 0
  );
}

/**
 * Say what is empty AND for whom: an operator in Marketing needs to know the
 * list is empty in Marketing, not on the machine (US-009.EC-3). A text that
 * finds nothing is named instead, once its own answer is on screen.
 */
export function emptySessionListMessage(
  search: string,
  view: SessionListViewModel,
  locale: Locale
): ReactNode {
  if (sessionListHasPriorityRows(view) || sessionListReadFailed(view)) return null;
  if (search !== "")
    return view.catalog?.placeholder ? null : (
      <SessionListNoMatch search={view.search ?? search} shelf={view.shelf} />
    );
  return `${emptyForScope(sessionListShelfNoun(view.shelf, locale), view.scopeLabel, locale)}.`;
}
