/** The session list's search: its field, the words for no result, and the way out of a shelf. */
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Button, Empty, Icon, SearchInput, cn } from "@compozy/ui";
import { Globe, MessagesSquare } from "@compozy/ui/icons";
import { use, type KeyboardEvent, type ReactNode, type RefObject } from "react";

import { SessionListMessageStatusContext } from "../../contexts/session-list-message-status-context-value";
import { useSessionListSearchScroll } from "../../hooks/use-session-list-search-scroll";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { firstSessionListResult } from "../../lib/session-list-stops";
import { sessionListNoMatchMessage, type SessionListShelf } from "../../lib/session-list-shelf";

export function SessionListSearchField({
  contentRef,
  inputRef,
  view,
  value,
  onChange,
}: {
  /** The list's root: the results that the field moves to are inside it. */
  contentRef: RefObject<HTMLElement | null>;
  inputRef: RefObject<HTMLInputElement | null>;
  view: Pick<SessionListViewModel, "groupFilters" | "shelf">;
  value: string;
  onChange: (search: string) => void;
}) {
  const locale = useLocale();
  const rememberScroll = useSessionListSearchScroll(contentRef, {
    searching: value.trim() !== "" || Boolean(view.groupFilters.q?.trim()),
    shelf: view.shelf,
  });
  const change = (next: string) => {
    if (value.trim() === "" && next.trim() !== "") rememberScroll();
    onChange(next);
  };
  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing) return;
    if (event.key === "Escape" && value !== "") {
      // The first Escape empties the field. The window and the selection keep theirs.
      event.preventDefault();
      event.stopPropagation();
      change("");
      return;
    }
    if (event.key !== "ArrowDown" || event.altKey || event.ctrlKey || event.metaKey) return;
    const first = contentRef.current ? firstSessionListResult(contentRef.current) : null;
    if (!first) return;
    event.preventDefault();
    first.focus();
  };
  return (
    <div className="px-3 pb-1.5">
      <SearchInput
        aria-label={m.session_sidebar_search_sessions({}, { locale })}
        containerClassName="min-w-0"
        onChange={change}
        onKeyDown={onKeyDown}
        placeholder={m.session_sidebar_search_placeholder({}, { locale })}
        ref={inputRef}
        value={value}
      />
    </div>
  );
}

/**
 * Says that no session has the text, on the shelf the search reads. It waits for the messages: a
 * list without a title match can still have a session where somebody said the words. A text
 * that the search refuses has its reason below the field.
 */
export function SessionListNoMatch({
  shelf,
  search,
  className,
}: {
  shelf: SessionListShelf;
  search: string;
  className?: string;
}) {
  const locale = useLocale();
  const messages = use(SessionListMessageStatusContext);
  if (messages !== "off" && messages !== "none") return null;
  return (
    <p
      className={cn("px-2 py-2 text-small-body text-muted-foreground", className)}
      data-slot="session-list-no-match"
      role="status"
    >
      {sessionListNoMatchMessage(shelf, search, locale)}
    </p>
  );
}

/** What an empty list shows: a sentence gets the empty state, and a search brings its own words. */
export function SessionListEmpty({ message }: { message: ReactNode }) {
  if (typeof message !== "string") return message;
  return (
    <Empty
      className="px-3 py-8"
      fill={false}
      icon={MessagesSquare}
      size="compact"
      title={message}
    />
  );
}

/** The last row of a search on the Archived or the Later shelf: the same text over every session. */
export function SessionListSearchAll({
  inputRef,
  setShelf,
}: {
  inputRef: RefObject<HTMLInputElement | null>;
  setShelf: SessionListViewModel["setShelf"];
}) {
  const locale = useLocale();
  const searchAll = () => {
    setShelf("active");
    // The row leaves with its shelf, so the focus goes back to the text it kept.
    inputRef.current?.focus();
  };
  return (
    <Button
      className="shrink-0 justify-start gap-2 px-2 text-muted-foreground"
      data-slot="session-list-search-all"
      onClick={searchAll}
      size="sm"
      type="button"
      variant="quiet"
    >
      <Icon as={Globe} size="sm" />
      {m.session_sidebar_search_all_sessions({}, { locale })}
    </Button>
  );
}
