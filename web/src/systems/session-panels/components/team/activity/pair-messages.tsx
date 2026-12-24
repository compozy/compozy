import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Button, Spinner, type TalkMessage } from "@compozy/ui";

import type { ActivityPages } from "../../../hooks/use-activity-pages";
import { useTeamPart } from "../../../hooks/use-team-part";
import type { ActivityPerson } from "../../../lib/team-run/activity-people";
import { joinTalk, pairCount } from "../../../lib/team-run/activity-talk";
import { authorName } from "../../../lib/team-run/activity-texts";
import { formatTeamClock } from "../../../lib/team-run/format";
import type { TeamPair } from "../../../lib/team-run/types";

interface EarlierTalkProps {
  loading: boolean;
  failed: boolean;
  /** Absent when no earlier page exists. */
  onLoad?: () => void;
  onRetry: () => void;
}

function EarlierTalk({ loading, failed, onLoad, onRetry }: EarlierTalkProps) {
  const locale = useLocale();
  if (loading) {
    return (
      <span className="flex items-center gap-2" role="status">
        <Spinner aria-hidden="true" className="size-3.5" />
        {m.swarm_activity_loading_earlier({}, { locale })}
      </span>
    );
  }
  if (failed) {
    return (
      <>
        <span role="alert">{m.swarm_activity_earlier_failed({}, { locale })}</span>
        <Button onClick={onRetry} size="sm" type="button" variant="secondary">
          {m.swarm_activity_try_again({}, { locale })}
        </Button>
      </>
    );
  }
  if (!onLoad) return null;
  return (
    <Button onClick={onLoad} size="sm" type="button" variant="quiet">
      {m.swarm_activity_load_earlier({}, { locale })}
    </Button>
  );
}

export interface PairMessagesProps {
  /** Its count has all messages of the pair. At a held moment it has only the loaded ones. */
  pair: TeamPair;
  messages: readonly TalkMessage[];
  people: readonly ActivityPerson[];
  pages: ActivityPages;
  onReadMessage: (number: number) => void;
}

/**
 * The messages between two members, each one a way into the full text. The messages that the tab did not
 * load come from the part of the pair.
 */
export function PairMessages({ pair, messages, people, pages, onReadMessage }: PairMessagesProps) {
  const locale = useLocale();
  const count = pairCount(pair);
  const part = messages.length < count ? pair.part : undefined;
  const talk = useTeamPart("talk", part);
  const shown = joinTalk(messages, talk.content ?? []);
  const loadPart = talk.more ? talk.loadMore : undefined;
  const loadPage = pages.canLoad ? pages.loadEarlier : undefined;
  return (
    <div
      className="mt-1 mb-2 flex flex-col border-l border-line pl-3"
      data-testid="team-pair-messages"
    >
      <ul className="m-0 flex list-none flex-col p-0">
        {shown.map(({ seq, at, from, headline }) => (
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
      {shown.length < count ? (
        <div className="flex flex-wrap items-center gap-x-2 px-1.5 py-1 text-meta text-muted-foreground">
          {m.swarm_activity_pair_loaded(
            { shown: shown.length.toLocaleString(locale), count: count.toLocaleString(locale) },
            { locale }
          )}
          <EarlierTalk
            failed={talk.status === "failed"}
            loading={part ? talk.status === "loading" : pages.loading}
            onLoad={part ? loadPart : loadPage}
            onRetry={talk.retry}
          />
        </div>
      ) : null}
    </div>
  );
}
