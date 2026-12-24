import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Button, Markdown, Spinner, TalkKindIcon } from "@compozy/ui";
import { Waypoints, X } from "@compozy/ui/icons";

import type { ActivityModel } from "../../../hooks/use-activity-model";
import { useTeamPart } from "../../../hooks/use-team-part";
import { threadOf } from "../../../lib/team-run/activity-talk";
import { authorName, readerNames } from "../../../lib/team-run/activity-texts";
import { formatTeamClock } from "../../../lib/team-run/format";
import type { TeamMessage } from "../../../lib/team-run/conversation-types";
import type { TeamMark, TeamNav, TeamRun } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { SectionHead } from "../parts/section-head";
import { ActivityMark } from "./activity-mark";
import { MarkLadder } from "./messages-view";

/** Conversation can hold the same message with its text. */
function heldMessage(run: TeamRun, number: number): TeamMessage | undefined {
  for (const entry of run.conversation?.entries ?? []) {
    if (entry.type === "message" && entry.number === number) return entry;
  }
  return undefined;
}

/** The complete text. It loads when the reader opens the message. */
function MessageText({ run, mark }: { run: TeamRun; mark: TeamMark }) {
  const locale = useLocale();
  const body = heldMessage(run, mark.number)?.body;
  const complete = body !== undefined && !body.truncated;
  const part = useTeamPart("text", complete ? undefined : (body?.part ?? mark.part));
  const text = part.content?.text ?? body?.text;
  return (
    <>
      {text && text.trim() !== mark.headline ? (
        <Markdown className="max-w-prose text-small-body text-fg-2">{text}</Markdown>
      ) : null}
      {part.status === "loading" ? (
        <p className="m-0 flex items-center gap-2 text-meta text-muted-foreground" role="status">
          <Spinner aria-hidden="true" className="size-3.5" />
          {m.swarm_activity_message_loading({}, { locale })}
        </p>
      ) : null}
      {part.status === "failed" ? (
        <div className="flex flex-wrap items-center gap-2 text-meta text-muted-foreground">
          <span role="alert">{m.swarm_activity_message_failed({}, { locale })}</span>
          <Button onClick={part.retry} size="sm" type="button" variant="secondary">
            {m.swarm_activity_try_again({}, { locale })}
          </Button>
        </div>
      ) : null}
    </>
  );
}

export interface MessageDetailProps {
  run: TeamRun;
  model: ActivityModel;
  mark: TeamMark;
  nav: TeamNav;
  store: TeamActivityStore;
}

/** One message beside the ladder: its full text and the thread that it belongs to. */
export function MessageDetail({ run, model, mark, nav, store }: MessageDetailProps) {
  const locale = useLocale();
  const { moment, people } = model;
  const author = authorName(mark.member, people, locale);
  const thread = threadOf(mark, moment.marks);
  const close = () => store.trigger.messagePicked({ message: null });
  const threadTitle = m.swarm_activity_message_thread({}, { locale });
  return (
    <article
      aria-label={m.swarm_activity_message_of({ author }, { locale })}
      className="flex min-w-0 flex-col gap-5"
      data-testid="team-message"
      onKeyDown={event => {
        if (event.key === "Escape") close();
      }}
    >
      <header className="flex items-center gap-3">
        <ActivityMark id={mark.member} people={people} size={36} />
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="text-body font-medium break-words text-fg-strong">{author}</span>
          <span className="text-meta text-muted-foreground tabular-nums">
            {m.swarm_activity_message_to_at(
              {
                readers: readerNames(mark.to, people, locale),
                time: formatTeamClock(mark.at, locale),
              },
              { locale }
            )}
          </span>
        </div>
        {mark.kind === "system" ? null : <TalkKindIcon kind={mark.kind} withWord />}
        <Button
          aria-label={m.swarm_activity_message_close({}, { locale })}
          className="-mr-1.5"
          onClick={close}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      <h3 className="m-0 text-heading font-medium text-balance text-fg-strong">{mark.headline}</h3>
      <MessageText key={mark.number} mark={mark} run={run} />
      <Button
        className="self-start"
        onClick={() => nav.openMessage(mark.number)}
        size="sm"
        type="button"
        variant="secondary"
      >
        {m.swarm_activity_message_open({}, { locale })}
      </Button>
      {thread.length > 1 ? (
        <section
          aria-label={threadTitle}
          className="flex min-w-0 flex-col gap-2 border-t border-line-soft pt-4"
        >
          <SectionHead count={thread.length} icon={Waypoints} title={threadTitle} />
          <MarkLadder
            hideFilter
            marks={thread}
            onSelect={message => store.trigger.messagePicked({ message })}
            people={people}
            selected={mark.number}
          />
        </section>
      ) : null}
    </article>
  );
}
