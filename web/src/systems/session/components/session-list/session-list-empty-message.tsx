import type { Locale } from "@compozy/i18n";
import type { ReactNode } from "react";

import { emptyForScope } from "@/systems/profiles";

import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import { sessionListShelfNoun } from "../../lib/session-list-shelf";
import { SessionListNoMatch } from "./session-list-search";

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
  if (sessionListHasPriorityRows(view)) return null;
  if (search !== "")
    return view.catalog?.placeholder ? null : (
      <SessionListNoMatch search={view.search ?? search} shelf={view.shelf} />
    );
  return `${emptyForScope(sessionListShelfNoun(view.shelf, locale), view.scopeLabel, locale)}.`;
}
