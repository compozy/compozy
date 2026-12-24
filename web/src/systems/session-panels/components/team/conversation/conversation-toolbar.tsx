import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { Button, SearchInput } from "@compozy/ui";
import { Search, X } from "@compozy/ui/icons";

import { useDebouncedInput } from "@/hooks/use-debounced-input";

import { useConversationState } from "../../../hooks/use-team-conversation";
import { FEED_SEARCH_DEBOUNCE_MS } from "../../../lib/panel-feed";
import { authorsOf, isKindView, kindsOf } from "../../../lib/team-run/conversation";
import type { TeamConversation } from "../../../lib/team-run/conversation-types";
import type { TeamRun } from "../../../lib/team-run/types";
import { nextView, type TeamConversationStore } from "../../../stores/team-conversation-store";
import { MemberTabs } from "./member-tabs";
import { ViewFilter } from "./view-filter";

/** The program refuses a longer search. */
const SEARCH_LENGTH = 200;

function foundText(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_conversation_found_one({}, { locale })
    : m.swarm_conversation_found({ count: count.toLocaleString(locale) }, { locale });
}

interface SearchFieldProps {
  query: string;
  total: number;
  store: TeamConversationStore;
}

function SearchField({ query, total, store }: SearchFieldProps) {
  const locale = useLocale();
  const { draftValue, setDraftValue } = useDebouncedInput({
    delayMs: FEED_SEARCH_DEBOUNCE_MS,
    externalValue: query,
    onCommit: value => store.trigger.queryChanged({ query: value }),
  });
  const label = m.swarm_conversation_search({}, { locale });
  return (
    <>
      <SearchInput
        aria-label={label}
        autoFocus
        containerClassName="min-w-0 flex-1"
        maxLength={SEARCH_LENGTH}
        onChange={setDraftValue}
        onKeyDown={event => {
          if (event.key !== "Escape" || event.nativeEvent.isComposing) return;
          event.preventDefault();
          event.stopPropagation();
          store.trigger.searchClosed();
        }}
        placeholder={label}
        value={draftValue}
      />
      {query === "" ? null : (
        <span className="shrink-0 text-meta text-subtle tabular-nums" role="status">
          {foundText(total, locale)}
        </span>
      )}
    </>
  );
}

export interface ConversationToolbarProps {
  run: TeamRun;
  conversation: TeamConversation;
  store: TeamConversationStore;
}

/** Whose messages, which ones, and the search in the full text of each message. */
export function ConversationToolbar({ run, conversation, store }: ConversationToolbarProps) {
  const locale = useLocale();
  const { filter, searching } = useConversationState(store);
  return (
    <div className="flex shrink-0 flex-col gap-1.5 border-b border-line-soft px-5 pt-3 pb-2 @min-[56rem]/team-panel:px-8">
      <div className="-ml-2.5 flex min-w-0">
        <MemberTabs
          names={authorsOf(conversation, run)}
          onSelect={member => store.trigger.memberPicked({ member })}
          selected={filter.member}
          total={isKindView(filter.view) ? undefined : conversation.total}
        />
      </div>
      <div className="flex min-h-8 items-center gap-2">
        {searching ? (
          <SearchField query={filter.query} store={store} total={conversation.total} />
        ) : (
          <ViewFilter
            kinds={kindsOf(conversation)}
            onSelect={view => store.trigger.viewPicked({ view: nextView(filter.view, view) })}
            selected={filter.view}
            total={conversation.total}
          />
        )}
        <Button
          aria-label={
            searching
              ? m.swarm_conversation_close_search({}, { locale })
              : m.swarm_conversation_search({}, { locale })
          }
          className="-mr-1.5"
          onClick={() => {
            if (searching) store.trigger.searchClosed();
            else store.trigger.searchOpened();
          }}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          {searching ? <X aria-hidden="true" /> : <Search aria-hidden="true" />}
        </Button>
      </div>
    </div>
  );
}
