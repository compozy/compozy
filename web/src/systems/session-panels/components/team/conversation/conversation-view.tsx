import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn } from "@compozy/ui";
import { SearchX } from "@compozy/ui/icons";
import { useRef, useState } from "react";

import { useConversationView } from "../../../hooks/use-conversation-view";
import { usePanelBlockHost } from "../../../hooks/use-panel-block-host";
import { useConversationState } from "../../../hooks/use-team-conversation";
import {
  isKindView,
  isNarrowed,
  type ConversationFilter,
} from "../../../lib/team-run/conversation";
import { authorText } from "../../../lib/team-run/conversation-talk";
import type { TeamConversation, TeamMessage } from "../../../lib/team-run/conversation-types";
import type { TeamFocus, TeamNav, TeamRun } from "../../../lib/team-run/types";
import type { TeamConversationStore } from "../../../stores/team-conversation-store";
import { ConversationComposer } from "./conversation-composer";
import { ConversationList } from "./conversation-list";
import { ConversationSummary } from "./conversation-summary";
import { ConversationToolbar } from "./conversation-toolbar";
import { kindPlural } from "./kind-look";
import type { ConversationMoves } from "./message-bubble";
import { MessageReader } from "./message-reader";

function noResultText({ view, member, query }: ConversationFilter, locale: Locale): string {
  if (query !== "") return m.swarm_conversation_no_match({ text: query }, { locale });
  const kind = isKindView(view) ? kindPlural(view, locale).toLocaleLowerCase(locale) : undefined;
  const name = member === null ? undefined : authorText({ from: member }, locale);
  if (kind === undefined) {
    return m.swarm_conversation_none_of_member({ member: name ?? "" }, { locale });
  }
  return name === undefined
    ? m.swarm_conversation_none_of_kind({ kind }, { locale })
    : m.swarm_conversation_none_of_member_kind({ member: name, kind }, { locale });
}

/** The filter found nothing. One button shows messages again. */
function NoResult({ filter, store }: { filter: ConversationFilter; store: TeamConversationStore }) {
  const locale = useLocale();
  const searched = filter.query !== "";
  return (
    <div
      className="flex flex-1 flex-col items-center justify-center gap-2 px-5 py-12 text-center text-small-body text-muted-foreground"
      data-testid="team-conversation-no-result"
    >
      <SearchX aria-hidden="true" className="size-5 text-subtle" />
      <p className="m-0 max-w-full wrap-anywhere" role="status">
        {noResultText(filter, locale)}
      </p>
      <Button
        className="mt-1"
        onClick={() => {
          if (searched) store.trigger.searchClosed();
          else store.trigger.highlightsRequested();
        }}
        size="sm"
        type="button"
        variant="secondary"
      >
        {searched
          ? m.swarm_conversation_clear_search({}, { locale })
          : m.swarm_conversation_show_highlights({}, { locale })}
      </Button>
    </div>
  );
}

function EmptyConversation({ finished }: { finished: boolean }) {
  const locale = useLocale();
  return (
    <p
      className="m-0 min-h-0 flex-1 px-5 py-6 text-small-body text-muted-foreground @min-[56rem]/team-panel:px-8"
      data-testid="team-conversation-empty"
    >
      {finished
        ? m.swarm_conversation_empty_finished({}, { locale })
        : m.swarm_conversation_empty({}, { locale })}
    </p>
  );
}

interface TalkAreaProps {
  run: TeamRun;
  conversation: TeamConversation;
  nav: TeamNav;
  store: TeamConversationStore;
  ready: boolean;
}

/** The chat, with the open message or a summary beside it. */
function TalkArea({ run, conversation, nav, store, ready }: TalkAreaProps) {
  const locale = useLocale();
  const { sendEvent } = usePanelBlockHost();
  const state = useConversationState(store);
  const { talk, rows, message } = useConversationView(run, conversation, state, ready);
  const opener = useRef<HTMLElement | null>(null);
  const { filter, opened } = state;

  const open = (number: number, content?: TeamMessage) => {
    if (opened === null && document.activeElement instanceof HTMLElement) {
      opener.current = document.activeElement;
    }
    store.trigger.messageOpened({ number, message: content });
  };
  const openNumber = (number: number) => open(number, talk.messages.get(number));
  const close = () => {
    store.trigger.messageClosed();
    const target = opener.current;
    opener.current = null;
    // A narrow chat shows again on the next frame.
    requestAnimationFrame(() => target?.focus({ preventScroll: true }));
  };
  const moves: ConversationMoves = {
    open: item => open(item.number, item),
    jump: number => store.trigger.jumped({ number }),
    openMember: nav.openMember,
    answer: number => nav.openNeed(String(number)),
  };

  return (
    <div className="relative flex min-h-0 flex-1 flex-col @min-[56rem]/team-panel:grid @min-[56rem]/team-panel:grid-cols-[minmax(0,1fr)_minmax(20rem,36%)] @min-[56rem]/team-panel:grid-rows-[minmax(0,1fr)]">
      <div
        className={cn(
          "flex min-h-0 min-w-0 flex-1 flex-col",
          // The covered chat keeps its place, and the keyboard cannot reach it.
          opened !== null && "invisible @min-[56rem]/team-panel:visible"
        )}
      >
        <ConversationToolbar conversation={conversation} run={run} store={store} />
        {rows.length === 0 && isNarrowed(filter) ? (
          <NoResult filter={filter} store={store} />
        ) : (
          <ConversationList
            conversation={conversation}
            filter={filter}
            key={state.epoch}
            moves={moves}
            opened={opened}
            ready={ready}
            rows={rows}
            sendEvent={sendEvent}
            state={state}
            store={store}
            talk={talk}
            target={state.target}
          />
        )}
      </div>
      <aside
        aria-label={
          opened === null
            ? m.swarm_conversation_summary({}, { locale })
            : m.swarm_conversation_open_message({}, { locale })
        }
        className={cn(
          "absolute inset-0 min-w-0 overflow-y-auto overscroll-contain px-5 pt-3 pb-8 @min-[56rem]/team-panel:static @min-[56rem]/team-panel:block @min-[56rem]/team-panel:border-l @min-[56rem]/team-panel:border-line-soft @min-[56rem]/team-panel:px-6 @min-[56rem]/team-panel:pt-5",
          opened === null && "hidden"
        )}
      >
        {opened === null ? (
          <ConversationSummary
            onOpen={openNumber}
            onOpenMap={() => nav.openActivity({ view: "map" })}
            talk={talk}
          />
        ) : (
          <MessageReader
            message={message}
            number={opened}
            onClose={close}
            onSelect={openNumber}
            talk={talk}
          />
        )}
      </aside>
    </div>
  );
}

export interface ConversationViewProps {
  run: TeamRun;
  conversation: TeamConversation;
  nav: TeamNav;
  store: TeamConversationStore;
  /** The content is from the current revision. */
  ready: boolean;
  focus?: Extract<TeamFocus, { tab: "messages" }>;
}

/** Conversation: the messages of the team as a chat, and the field that writes to it. */
export function ConversationView({
  run,
  conversation,
  nav,
  store,
  ready,
  focus,
}: ConversationViewProps) {
  const locale = useLocale();
  const { filter, searching } = useConversationState(store);
  const { composer, entries, newer = false } = conversation;
  const [started, setStarted] = useState(entries.length > 0);
  if (!started && entries.length > 0) setStarted(true);
  const finished = run.state === "finished";
  const plain = !isNarrowed(filter) && !searching;

  return (
    <section
      aria-label={m.swarm_conversation_back({}, { locale })}
      className="flex min-h-0 min-w-0 flex-1 flex-col"
      data-testid="team-conversation"
    >
      {started || !plain ? (
        <TalkArea conversation={conversation} nav={nav} ready={ready} run={run} store={store} />
      ) : (
        <EmptyConversation finished={finished} />
      )}
      {composer && !finished ? (
        <ConversationComposer
          block={composer}
          key={focus?.to === undefined ? "draft" : `to-${focus.key}`}
          onSent={() => store.trigger.messageSent({ newer })}
          run={run}
          request={focus}
        />
      ) : null}
      {finished ? (
        <p className="m-0 shrink-0 border-t border-line-soft px-5 py-3 text-meta text-muted-foreground @min-[56rem]/team-panel:px-8">
          {m.swarm_conversation_finished({}, { locale })}
        </p>
      ) : null}
    </section>
  );
}
