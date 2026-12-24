import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Button, type TalkMessage } from "@compozy/ui";

import type { ActivityPages } from "../../../hooks/use-activity-pages";
import type { ActivityPerson } from "../../../lib/team-run/activity-people";
import { authorName } from "../../../lib/team-run/activity-texts";
import { formatTeamClock } from "../../../lib/team-run/format";

export interface PairMessagesProps {
  messages: readonly TalkMessage[];
  /** All messages of the pair. The loaded part can have fewer. */
  count: number;
  people: readonly ActivityPerson[];
  pages: ActivityPages;
  onReadMessage: (number: number) => void;
}

/** The messages between two members, each one a way into the full text. */
export function PairMessages({ messages, count, people, pages, onReadMessage }: PairMessagesProps) {
  const locale = useLocale();
  return (
    <div
      className="mt-1 mb-2 flex flex-col border-l border-line pl-3"
      data-testid="team-pair-messages"
    >
      <ul className="m-0 flex list-none flex-col p-0">
        {messages.map(({ seq, at, from, headline }) => (
          <li key={seq}>
            <button
              className="flex w-full items-baseline gap-2.5 rounded-sm px-1.5 py-1.5 text-left text-meta outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset"
              onClick={() => onReadMessage(seq)}
              type="button"
            >
              <span className="shrink-0 text-subtle tabular-nums">
                {formatTeamClock(at, locale)}
              </span>
              <span className="max-w-1/3 shrink-0 font-medium break-words text-fg-2">
                {authorName(from, people, locale)}
              </span>
              <span className="min-w-0 text-fg-2">{headline}</span>
            </button>
          </li>
        ))}
      </ul>
      {messages.length < count ? (
        <div className="flex flex-wrap items-center gap-x-2 px-1.5 py-1 text-meta text-muted-foreground">
          {m.swarm_activity_pair_loaded(
            {
              shown: messages.length.toLocaleString(locale),
              count: count.toLocaleString(locale),
            },
            { locale }
          )}
          {pages.canLoad && !pages.loading ? (
            <Button onClick={pages.loadEarlier} size="sm" type="button" variant="quiet">
              {m.swarm_activity_load_earlier({}, { locale })}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
