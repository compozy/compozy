/** What the search adds to the list: its notes, and its rows below the groups. */
import * as m from "@compozy/i18n/messages/session_list";
import * as sidebar from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { useSelector, useStore } from "@xstate/store-react";
import type { ReactNode } from "react";

import type { SessionListMessages } from "../../hooks/use-session-list-messages";
import { requestSessionFind } from "../../lib/session-find-request";
import type { SessionListSearchRow } from "../../lib/session-list-messages";
import { sessionSearchGroupLogic } from "../../stores/session-search-group-store";
import type { SessionListTarget } from "../../types";
import { SessionSearchNote } from "../session-search/session-search-note";
import { SessionSearchResultRow } from "../session-search/session-search-result-row";
import { SessionListGroupToggle } from "./session-list-group-toggle";

/** Directly below the field: what the search cannot answer, and the count for a screen reader. */
export function SessionListSearchNotes({ search }: { search: SessionListMessages }) {
  const locale = useLocale();
  const count = search.settledCount ?? 0;
  return (
    <>
      {/* The region stays in the page: a region that comes with its text is not read. */}
      <p aria-live="polite" className="sr-only" data-slot="session-list-search-count">
        {count === 0
          ? null
          : count === 1
            ? m.session_list_search_one_result({}, { locale })
            : m.session_list_search_results({ count: count.toLocaleString(locale) }, { locale })}
        {search.settledCount !== null && search.limited ? (
          <span className="block">{m.session_list_search_limited({}, { locale })}</span>
        ) : null}
      </p>
      <SessionSearchNote
        className="px-4 pt-0 pb-2"
        filterProblems={search.filterProblems}
        incompleteComputers={search.incompleteComputers}
        index={search.index}
        olderComputers={search.olderComputers}
        truncated={search.limited}
      />
    </>
  );
}

/**
 * One result. It is a stop of the keyboard walk, and not a session row: a selection, a drag and a
 * folder move act on sessions of the list, and they never take it.
 */
function SearchResult({
  row,
  busy,
  onSelectSession,
}: {
  row: SessionListSearchRow;
  busy: boolean;
  onSelectSession: (session: SessionListTarget) => void;
}) {
  const open = () => {
    if (busy) return;
    const { target, find } = row;
    if (find) requestSessionFind({ sessionId: target.id, computerId: target.computerId }, find);
    onSelectSession(target);
  };
  return (
    <button
      aria-disabled={busy || undefined}
      className="flex w-full min-w-0 items-start gap-2 rounded-md px-2 py-2.5 text-left outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
      data-session-id={row.target.id}
      data-sidebar-stop="session"
      data-slot="session-list-search-result"
      onClick={open}
      type="button"
    >
      <SessionSearchResultRow result={row.view} size="list" />
    </button>
  );
}

function SearchGroup({
  title,
  rows,
  truncated,
  busy,
  onSelectSession,
}: {
  title: string;
  rows: readonly SessionListSearchRow[];
  /** The group has more rows than the search sent. */
  truncated: boolean;
  busy: boolean;
  onSelectSession: (session: SessionListTarget) => void;
}) {
  const locale = useLocale();
  const group = useStore(sessionSearchGroupLogic);
  const collapsed = useSelector(group, state => state.context.collapsed);
  const count = rows.length.toLocaleString(locale);
  return (
    <section
      aria-busy={busy || undefined}
      aria-label={title}
      className="flex shrink-0 flex-col gap-0.5"
      data-slot="session-list-search-group"
    >
      <div className="flex min-h-7 min-w-0 items-center">
        <SessionListGroupToggle
          collapsed={collapsed}
          count={truncated ? `${count}+` : count}
          identity={<span className="truncate font-medium text-fg">{title}</span>}
          onToggle={() => group.trigger.toggled()}
        />
      </div>
      {collapsed ? null : (
        <div className="flex flex-col gap-0.5 pl-2.5">
          {rows.map(row => (
            <SearchResult busy={busy} key={row.key} onSelectSession={onSelectSession} row={row} />
          ))}
        </div>
      )}
    </section>
  );
}

/** The end of the list while it has a text: what the search found, then the way out of a shelf. */
export function SessionListSearchTail({
  search,
  onSelectSession,
  children,
}: {
  search: SessionListMessages;
  onSelectSession: (session: SessionListTarget) => void;
  children?: ReactNode;
}) {
  const locale = useLocale();
  return (
    <>
      {search.titles.length > 0 ? (
        <SearchGroup
          busy={search.busy}
          onSelectSession={onSelectSession}
          rows={search.titles}
          truncated={search.truncatedGroups.sessions}
          title={sidebar.session_sidebar_sessions({}, { locale })}
        />
      ) : null}
      {search.targets.length > 0 ? (
        <SearchGroup
          busy={search.busy}
          onSelectSession={onSelectSession}
          rows={search.targets}
          truncated={search.truncatedGroups.targets}
          title={m.session_list_search_files_and_commands({}, { locale })}
        />
      ) : null}
      {search.messages.length > 0 ? (
        <SearchGroup
          busy={search.busy}
          onSelectSession={onSelectSession}
          rows={search.messages}
          truncated={search.truncatedGroups.messages}
          title={m.session_list_in_messages({}, { locale })}
        />
      ) : null}
      {children}
    </>
  );
}
