import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { Button, Spinner, VirtualList } from "@compozy/ui";
import { ArrowDown, Moon } from "@compozy/ui/icons";
import { useRef } from "react";

import {
  useConversationList,
  type UseConversationListInput,
} from "../../../hooks/use-conversation-list";
import { usePanelFeedEarlier } from "../../../hooks/use-panel-feed-earlier";
import type { ConversationRow } from "../../../lib/team-run/conversation";
import type { ConversationTalk } from "../../../lib/team-run/conversation-talk";
import { formatTeamDuration } from "../../../lib/team-run/format";
import type { ConversationState } from "../../../stores/team-conversation-store";
import { ListDivider } from "./list-divider";
import { MessageBubble, type ConversationMoves } from "./message-bubble";
import { NotesRow } from "./notes-row";

interface RowProps {
  row: ConversationRow;
  state: ConversationState;
  talk: ConversationTalk;
  moves: ConversationMoves;
  onToggleNotes: (first: number) => void;
  onMarkEnd: () => void;
}

function Row({ row, state, talk, moves, onToggleNotes, onMarkEnd }: RowProps) {
  const locale = useLocale();
  switch (row.type) {
    case "new":
      return <ListDivider fresh>{m.swarm_conversation_new({}, { locale })}</ListDivider>;
    case "quiet":
      return (
        <ListDivider>
          <Moon aria-hidden="true" className="size-3.5" />
          {m.swarm_conversation_quiet_for(
            { time: formatTeamDuration(row.length, locale) },
            { locale }
          )}
        </ListDivider>
      );
    case "notes":
      return (
        <NotesRow
          moves={moves}
          notes={row.notes}
          onToggle={() => onToggleNotes(row.notes.first)}
          open={state.unfolded.includes(row.notes.first)}
          opened={state.opened}
          talk={talk}
        />
      );
    case "message":
      return (
        <MessageBubble
          above={row.above}
          marked={state.marked === row.message.number}
          message={row.message}
          moves={moves}
          onMarkEnd={onMarkEnd}
          selected={state.opened === row.message.number}
          talk={talk}
        />
      );
  }
}

/** The page before the first loaded message. */
function EarlierButton({
  status,
  onLoad,
}: {
  status: ReturnType<typeof usePanelFeedEarlier>["status"];
  onLoad: () => void;
}) {
  const locale = useLocale();
  return (
    <div className="flex flex-wrap items-center justify-center gap-2 px-5 pt-4 text-meta text-muted-foreground">
      {status === "failed" ? (
        <span role="alert">{m.swarm_conversation_earlier_failed({}, { locale })}</span>
      ) : null}
      <Button
        aria-busy={status === "loading" || undefined}
        disabled={status === "loading"}
        onClick={onLoad}
        size="sm"
        type="button"
        variant={status === "failed" ? "secondary" : "quiet"}
      >
        {status === "loading" ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
        {status === "loading"
          ? m.swarm_conversation_loading_earlier({}, { locale })
          : status === "failed"
            ? m.swarm_conversation_try_again({}, { locale })
            : m.swarm_conversation_load_earlier({}, { locale })}
      </Button>
    </div>
  );
}

function NewestButton({ count, onClick }: { count: number; onClick: () => void }) {
  const locale = useLocale();
  return (
    <Button
      className="absolute bottom-3 left-1/2 z-10 -translate-x-1/2 shadow-pop"
      onClick={onClick}
      size="sm"
      type="button"
      variant="secondary"
    >
      <ArrowDown aria-hidden="true" />
      {count === 0
        ? m.swarm_conversation_newest({}, { locale })
        : count === 1
          ? m.swarm_conversation_new_below_one({}, { locale })
          : m.swarm_conversation_new_below({ count: count.toLocaleString(locale) }, { locale })}
    </Button>
  );
}

export interface ConversationListProps extends Omit<UseConversationListInput, "rootRef"> {
  state: ConversationState;
  talk: ConversationTalk;
  moves: ConversationMoves;
  sendEvent?: (handler: string, args?: readonly unknown[]) => void;
}

/** The chat. It opens on its newest message, and it draws only the messages near the screen. */
export function ConversationList({
  state,
  talk,
  moves,
  sendEvent,
  ...input
}: ConversationListProps) {
  const locale = useLocale();
  const { conversation, store, filter } = input;
  const rootRef = useRef<HTMLDivElement>(null);
  const { list, newBelow, goToNewest, holdPlace } = useConversationList({ ...input, rootRef });
  const earlier = usePanelFeedEarlier(
    {
      first: conversation.first,
      last: conversation.last,
      total: conversation.total,
      has_earlier: conversation.hasEarlier,
    },
    (handler, payload) => sendEvent?.(handler, [{ block: conversation.feedId, ...payload }])
  );
  // Only the list of all messages has numbers without gaps. Another list asks from its edge.
  const through = filter.view === "all" && filter.member === null && filter.query === "";
  return (
    <div className="relative flex min-h-0 flex-1 flex-col" ref={rootRef}>
      <VirtualList
        aria-label={m.swarm_conversation_list({}, { locale })}
        className="flex min-h-0 flex-1 flex-col pt-5 outline-none focus-visible:shadow-focus-inset [&>:last-child]:mt-auto [&>:last-child]:shrink-0"
        header={
          conversation.hasEarlier ? (
            <EarlierButton
              onLoad={() => earlier.request(through ? undefined : 1)}
              status={earlier.status}
            />
          ) : null
        }
        list={list}
        renderItem={row => (
          <div className="px-5 pb-4 @min-[56rem]/team-panel:px-8">
            <Row
              moves={{
                ...moves,
                openMember: name => {
                  holdPlace(row.key);
                  moves.openMember(name);
                },
              }}
              onMarkEnd={() => store.trigger.markEnded()}
              onToggleNotes={first => store.trigger.notesToggled({ first })}
              row={row}
              state={state}
              talk={talk}
            />
          </div>
        )}
        role="feed"
        tabIndex={0}
      />
      {newBelow === null ? null : <NewestButton count={newBelow} onClick={goToNewest} />}
    </div>
  );
}
