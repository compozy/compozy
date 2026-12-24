import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { Gavel, Network, Waypoints } from "@compozy/ui/icons";

import { authorText, type ConversationTalk } from "../../../lib/team-run/conversation-talk";
import { formatTeamClock } from "../../../lib/team-run/format";
import type { TeamMark } from "../../../lib/team-run/types";
import { ActivityMark } from "../activity/activity-mark";
import { SectionHead } from "../parts/section-head";

const ROW =
  "-mx-2 flex w-[calc(100%+1rem)] flex-col gap-1.5 rounded-md px-2 py-2.5 text-left outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset";

interface RowProps {
  talk: ConversationTalk;
  onOpen: (number: number) => void;
}

function DecisionRow({ mark, talk, onOpen }: RowProps & { mark: TeamMark }) {
  const locale = useLocale();
  const { member, number, headline, at } = mark;
  return (
    <button className={ROW} onClick={() => onOpen(number)} type="button">
      <span className="text-small-body text-fg">{headline}</span>
      <span className="flex items-center gap-1.5 text-meta text-subtle tabular-nums">
        <ActivityMark id={member} people={talk.people} size={16} />
        {m.swarm_conversation_author_time(
          {
            author: authorText(talk.messages.get(number) ?? { from: member }, locale),
            time: formatTeamClock(at, locale),
          },
          { locale }
        )}
      </span>
    </button>
  );
}

function ThreadRow({ thread, talk, onOpen }: RowProps & { thread: readonly TeamMark[] }) {
  const locale = useLocale();
  const [first] = thread;
  const last = thread.at(-1);
  if (!first || !last) return null;
  const authors = [...new Set(thread.map(mark => mark.member))];
  return (
    <button className={ROW} onClick={() => onOpen(last.number)} type="button">
      <span className="text-small-body text-fg">{first.headline}</span>
      <span className="flex items-center gap-2 text-meta text-subtle tabular-nums">
        <span className="flex -space-x-1">
          {authors.map(id => (
            <ActivityMark id={id} key={id} people={talk.people} size={16} />
          ))}
        </span>
        {m.swarm_conversation_thread_facts(
          {
            messages: m.swarm_conversation_found(
              { count: thread.length.toLocaleString(locale) },
              { locale }
            ),
            time: formatTeamClock(last.at, locale),
          },
          { locale }
        )}
      </span>
    </button>
  );
}

export interface ConversationSummaryProps extends RowProps {
  onOpenMap: () => void;
}

/** Beside the chat of a wide panel: the decisions, and the threads with more than one message. */
export function ConversationSummary({ talk, onOpen, onOpenMap }: ConversationSummaryProps) {
  const locale = useLocale();
  const { decisions, threads } = talk;
  const decided = m.swarm_conversation_decided({}, { locale });
  const threadsTitle = m.swarm_conversation_threads({}, { locale });
  return (
    <div className="flex flex-col gap-7" data-testid="team-conversation-summary">
      {decisions.length > 0 ? (
        <section aria-label={decided} className="flex flex-col gap-1">
          <SectionHead count={decisions.length} icon={Gavel} title={decided} />
          {decisions.map(mark => (
            <DecisionRow key={mark.number} mark={mark} onOpen={onOpen} talk={talk} />
          ))}
        </section>
      ) : null}
      {threads.length > 0 ? (
        <section aria-label={threadsTitle} className="flex flex-col gap-1">
          <SectionHead count={threads.length} icon={Waypoints} title={threadsTitle} />
          {threads.map(thread => (
            <ThreadRow key={thread[0]?.number} onOpen={onOpen} talk={talk} thread={thread} />
          ))}
        </section>
      ) : null}
      <Button
        className="self-start"
        onClick={onOpenMap}
        size="sm"
        type="button"
        variant="secondary"
      >
        <Network aria-hidden="true" />
        {m.swarm_conversation_see_map({}, { locale })}
      </Button>
    </div>
  );
}
