import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { Pin } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Empty } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { emptyForScope } from "@/systems/profiles";

import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { sessionListHasPriorityRows } from "../../lib/session-list-needs-you";
import { sessionListShelfNoun } from "../../lib/session-list-shelf";
import { SessionListAlwaysOnEmpty } from "./session-list-always-on-shelf";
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
  locale: Locale,
  testIdPrefix: string,
  multiComputer = false
): ReactNode {
  if (sessionListHasPriorityRows(view) || sessionListReadFailed(view)) return null;
  if (search !== "")
    return view.catalog?.placeholder ? null : (
      <SessionListNoMatch search={view.search ?? search} shelf={view.shelf} />
    );
  return sessionListShelfEmpty(view, locale, testIdPrefix, multiComputer);
}

/**
 * An empty shelf. The Pinned shelf says how to pin (US-001 EC-1) and the Always-on shelf offers
 * Add always-on agent (US-002 EC-1); every other shelf names what it would list. A list of several
 * computers adds agents from each computer's own list, as its `+` does.
 */
export function sessionListShelfEmpty(
  view: SessionListViewModel,
  locale: Locale,
  testIdPrefix: string,
  multiComputer = false
): ReactNode {
  const title = `${emptyForScope(sessionListShelfNoun(view.shelf, locale), view.scopeLabel, locale)}.`;
  if (view.shelf === "always_on") {
    return (
      <SessionListAlwaysOnEmpty
        canAdd={!multiComputer && !isRemoteComputerId(view.computerId)}
        testIdPrefix={testIdPrefix}
        view={view}
      />
    );
  }
  if (view.shelf === "pinned") {
    return (
      <Empty
        className="px-3 py-8"
        data-testid={`${testIdPrefix}-pinned-empty`}
        description={m.session_sidebar_choose_pin_to_top_on_a_session_to({}, { locale })}
        fill={false}
        icon={Pin}
        size="compact"
        title={title}
      />
    );
  }
  return title;
}
