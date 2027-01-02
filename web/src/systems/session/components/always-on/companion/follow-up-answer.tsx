import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { MetaLine, Pill, localeFormatter } from "@compozy/ui";
import {
  followUpAnswer,
  followUpHasSource,
  isWait,
  type FollowUpAnswer as Answer,
} from "../../../lib/companion-follow-up-answer";
import type { CompanionFollowUps, FollowUpItem } from "../../../lib/companion-follow-ups";
import { reportClock } from "../../../lib/session-away";

interface Props {
  item: FollowUpItem;
  followUps: CompanionFollowUps;
}

const arrival = localeFormatter(Intl.DateTimeFormat, {
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

function answerLine(answer: Answer, person: string, locale: Locale): string {
  if (answer.reason === "unreadable") {
    return m.session_background_follow_unreadable({ person }, { locale });
  }
  if (answer.reason === "no_file") {
    return m.session_background_follow_no_file({ person }, { locale });
  }
  const wrote = m.session_background_follow_wrote({ person, text: answer.text }, { locale });
  if (answer.reason === "refused") return wrote;
  const why =
    answer.reason === "names_none"
      ? m.session_background_follow_names_none({}, { locale })
      : m.session_background_follow_not_approval({}, { locale });
  return `${wrote} ${why}`;
}

/** The message that arrived and did not close the wait. Its text is external, so it stays plain. */
export function FollowUpAnswer({ item, followUps }: Props) {
  const locale = useLocale();
  const answer = followUpAnswer(item, [...followUps.items, ...followUps.due]);
  if (!answer) return null;
  return (
    <div
      className="flex flex-col gap-1 rounded-md bg-sunken px-3 py-2"
      data-testid="companion-follow-up-answer"
      data-reason={answer.reason}
    >
      <p className="text-pretty text-fg-2">{answerLine(answer, item.person ?? "", locale)}</p>
      <div className="flex flex-wrap items-center gap-2">
        <MetaLine className="text-meta text-muted-foreground tabular-nums">
          {answer.at ? (
            <MetaLine.Item>
              <time dateTime={answer.at}>{arrival(locale).format(new Date(answer.at))}</time>
            </MetaLine.Item>
          ) : null}
          <MetaLine.Item>{m.session_background_follow_still_waiting({}, { locale })}</MetaLine.Item>
        </MetaLine>
        {answer.reason === "refused" ? (
          <Pill size="xs" tone="neutral">
            {m.session_background_follow_refused({}, { locale })}
          </Pill>
        ) : null}
      </div>
    </div>
  );
}

function sourceName(tool: string): string {
  const service = tool.match(/^mcp__(.+?)__/u)?.[1] ?? tool;
  return service.toLowerCase() === "gmail" ? "Gmail" : service;
}

/** What the last check of this wait says. A failed source never reads as "no answer". */
export function FollowUpCheck({ item, followUps }: Props) {
  const locale = useLocale();
  if (!followUpHasSource(item)) {
    return (
      <p className="text-muted-foreground">{m.session_background_follow_unbound({}, { locale })}</p>
    );
  }
  switch (item.last_check_error || "") {
    case "":
      return isWait(item) && item.last_check_at && !item.answer_message_id ? (
        <p className="text-muted-foreground">
          {m.session_background_follow_no_answer({}, { locale })}
        </p>
      ) : null;
    case "answer_unreadable":
      return null;
    case "unverified_read":
    case "expected_args_mismatch":
      return (
        <p className="text-muted-foreground">
          {m.session_background_follow_unverified({}, { locale })}
        </p>
      );
    default: {
      const source = sourceName(item.source_tool ?? "");
      return (
        <p className="text-warning">
          {followUps.nextCheckAt
            ? m.session_background_follow_retry_at(
                { source, time: reportClock(followUps.nextCheckAt) },
                { locale }
              )
            : m.session_background_follow_failed({ source }, { locale })}
        </p>
      );
    }
  }
}
