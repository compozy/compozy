import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { cn, Time } from "@compozy/ui";
import { Fragment, type ReactNode } from "react";

import {
  AgentIdentityLabel,
  AgentIdentityMark,
} from "@/systems/agent/components/agent-identity-mark";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { ProfileOwnerTag } from "@/systems/profiles/components/profile-owner-tag";

import { sessionAttentionClass, toSessionBadge } from "../../lib/session-badge";
import {
  sessionSearchShelfLabel,
  type SessionSearchResultView,
  type SessionSearchSaid,
} from "../../lib/session-search-row";
import { sessionSearchUses } from "../../lib/session-search-uses";
import { SessionBadgeMark } from "../session-badge-mark";
import { SearchSegments } from "./search-segments";
import { SessionSearchUsedLine } from "./session-search-used";

/** `root`: the short form of the palette root. `view`: a full list. `list`: a narrow column. */
export type SessionSearchResultSize = "root" | "view" | "list";

export interface SessionSearchResultRowProps {
  result: SessionSearchResultView;
  size?: SessionSearchResultSize;
}

function matchWord(count: number, locale: Locale): string {
  return count === 1
    ? m.session_list_search_one_match({}, { locale })
    : m.session_list_search_matches({ count: count.toLocaleString(locale) }, { locale });
}

/** The state shows only while it asks for something: a finished session is not news here. */
function liveWord(badge: SessionSearchResultView["badge"], locale: Locale) {
  if (sessionAttentionClass(badge, locale) === "needs-you") {
    return <span className="text-attn">{m.session_list_needs_you({}, { locale })}</span>;
  }
  if (toSessionBadge(badge) === "running") {
    return <span className="text-success">{m.session_list_working({}, { locale })}</span>;
  }
  return null;
}

function ResultMark({ result, size }: Required<SessionSearchResultRowProps>) {
  if (size === "list") {
    // The last line has the words for a state that asks for something.
    return (
      <span aria-hidden="true" className="grid h-5 w-4 shrink-0 place-items-center self-start">
        <SessionBadgeMark badge={result.badge} />
      </span>
    );
  }
  return (
    <AgentIdentityMark
      aria-hidden="true"
      className="self-start"
      name={result.agentName}
      quietIdle
      size={20}
    />
  );
}

/** Who wrote the sentence, as the reader names them. */
function authorLabel(said: SessionSearchSaid, agentLabel: string, locale: Locale): string {
  if (said.author === "operator") return m.session_list_search_author_you({}, { locale });
  if (said.author === "automation") return m.session_list_search_author_automation({}, { locale });
  if (said.author === "session") {
    return said.senderTitle
      ? m.session_list_search_author_from({ title: said.senderTitle }, { locale })
      : m.session_list_search_author_other_session({}, { locale });
  }
  return agentLabel;
}

function ResultSentence({
  said,
  size,
}: {
  said: SessionSearchSaid;
  size: SessionSearchResultSize;
}) {
  const locale = useLocale();
  const { label } = useAgentIdentityView(said.agentName);
  const author = authorLabel(said, label, locale);
  return (
    <span
      className={cn(
        "text-small-body leading-5 whitespace-normal text-fg-2",
        size === "root" ? "line-clamp-1" : "line-clamp-2"
      )}
      data-slot="session-search-sentence"
    >
      <span className="text-subtle">
        {said.childTitle
          ? m.session_list_search_author_in_child({ author, title: said.childTitle }, { locale })
          : author}
        :{" "}
      </span>
      <SearchSegments segments={said.segments} />
    </span>
  );
}

/** The last line: who worked, where, and the shelf that holds the session. */
function ResultContext({ result }: { result: SessionSearchResultView }) {
  const locale = useLocale();
  const { matchCount, said, used } = result;
  const parts: { id: string; node: ReactNode }[] = [
    { id: "live", node: liveWord(result.badge, locale) },
    // The sentence already names who worked, and the target is what counts for a file.
    { id: "agent", node: said || used ? null : <AgentIdentityLabel name={result.agentName} /> },
    { id: "pull-request", node: result.pullRequestLabel },
    { id: "place", node: result.place },
    { id: "shelf", node: sessionSearchShelfLabel(result.shelf, locale) },
  ].filter(part => Boolean(part.node));
  // One sentence is the match that the row shows. A count adds something from the second one.
  const matches = matchCount > (said ? 1 : 0) ? matchWord(matchCount, locale) : null;
  const count = used ? sessionSearchUses(used, locale) : matches;
  if (parts.length === 0 && count === null && result.owner === undefined) return null;
  return (
    <span className="flex min-w-0 items-center gap-3 text-eyebrow text-subtle">
      <span className="flex min-w-0 flex-1 items-center gap-1.5">
        {result.owner ? (
          <ProfileOwnerTag className="shrink-0" compact owner={result.owner} size="xs" />
        ) : null}
        <span className="min-w-0 truncate">
          {parts.map((part, index) => (
            <Fragment key={part.id}>
              {index > 0 ? <span aria-hidden="true"> · </span> : null}
              {part.node}
            </Fragment>
          ))}
        </span>
      </span>
      {count === null ? null : <span className="shrink-0 tabular-nums">{count}</span>}
    </span>
  );
}

/**
 * One result of a session search: the title with its age, what was said, and where. It draws the
 * content only. The row around it, with its selection and its action, belongs to the surface.
 */
export function SessionSearchResultRow({ result, size = "view" }: SessionSearchResultRowProps) {
  return (
    <>
      <ResultMark result={result} size={size} />
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex min-w-0 items-baseline gap-3">
          <span className="min-w-0 flex-1 truncate text-item-title leading-5 font-medium text-fg">
            <SearchSegments segments={result.title} />
          </span>
          {result.at ? (
            <Time className="shrink-0 text-eyebrow text-subtle" iso={result.at} mode="compact" />
          ) : null}
        </span>
        {result.said ? <ResultSentence said={result.said} size={size} /> : null}
        {result.used ? <SessionSearchUsedLine used={result.used} /> : null}
        <ResultContext result={result} />
      </span>
    </>
  );
}
