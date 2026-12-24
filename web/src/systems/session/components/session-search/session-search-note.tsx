import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { cn, Spinner } from "@compozy/ui";
import { TriangleAlert } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import type { SessionSearchIncompleteComputer } from "../../hooks/use-session-search";
import type { SessionSearchIndexSummary } from "../../types";

export interface SessionSearchNoteProps {
  /** The state of the message index. `null` before the first answer. */
  index: SessionSearchIndexSummary | null;
  /** Connected computers whose version has no message search. */
  olderComputers?: readonly string[];
  /** The other connected computers that miss some sessions or did not answer. */
  incompleteComputers?: readonly SessionSearchIncompleteComputer[];
  /** A group on screen has more results, or the search did not read everything for it. */
  truncated?: boolean;
  /** Why a filter word of the text gave no result. */
  filterProblems?: readonly string[];
  className?: string;
}

/** "Preparing message search · 1,240 of 5,200 sessions" */
function IndexProgress({
  index,
  text,
  locale,
}: {
  index: SessionSearchIndexSummary;
  text: string;
  locale: Locale;
}) {
  return (
    <span>
      {text} ·{" "}
      <span className="tabular-nums">
        {m.session_list_search_progress(
          {
            indexed: index.indexed_sessions.toLocaleString(locale),
            total: index.total_sessions.toLocaleString(locale),
          },
          { locale }
        )}
      </span>{" "}
      {m.session_list_search_progress_sessions({}, { locale })}
    </span>
  );
}

/** What an index lacks. The index of another computer comes with the name of that computer. */
function indexNote(index: SessionSearchIndexSummary | null, locale: Locale, computer?: string) {
  if (index?.state === "building") {
    const text = computer
      ? m.session_list_search_computer_preparing({ computer }, { locale })
      : m.session_list_search_preparing({}, { locale });
    return {
      busy: true,
      content: <IndexProgress index={index} locale={locale} text={text} />,
    };
  }
  if (index?.state === "degraded") {
    const text = computer
      ? m.session_list_search_computer_incomplete({ computer }, { locale })
      : m.session_list_search_incomplete({}, { locale });
    return {
      busy: false,
      content: <IndexProgress index={index} locale={locale} text={text} />,
    };
  }
  if (index?.state === "unavailable") {
    const text = computer
      ? m.session_list_search_computer_unavailable({ computer }, { locale })
      : m.session_list_search_unavailable({}, { locale });
    return { busy: false, content: text };
  }
  return null;
}

function computerNote({ name, index }: SessionSearchIncompleteComputer, locale: Locale) {
  if (index !== null) return indexNote(index, locale, name);
  return {
    busy: false,
    content: m.session_list_search_computer_no_answer({ computer: name }, { locale }),
  };
}

function NoteLine({
  announced = true,
  busy = false,
  className,
  children,
}: {
  /** Off when the result count already says the same to a screen reader. */
  announced?: boolean;
  busy?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <p
      className={cn("flex items-center gap-2 px-3 pt-2 text-small-body text-subtle", className)}
      role={announced ? "status" : undefined}
    >
      {busy ? (
        <Spinner className="size-3" />
      ) : (
        <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
      )}
      {children}
    </p>
  );
}

/** What the search cannot answer now, in one quiet line for each reason. */
export function SessionSearchNote({
  index,
  olderComputers = [],
  incompleteComputers = [],
  truncated = false,
  filterProblems = [],
  className,
}: SessionSearchNoteProps) {
  const locale = useLocale();
  const note = indexNote(index, locale);
  return (
    <>
      {note ? (
        <NoteLine busy={note.busy} className={className}>
          {note.content}
        </NoteLine>
      ) : null}
      {filterProblems.map(problem => (
        <NoteLine className={className} key={problem}>
          {problem}
        </NoteLine>
      ))}
      {olderComputers.map(computer => (
        <NoteLine className={className} key={computer}>
          {m.session_list_search_older_computer({ computer }, { locale })}
        </NoteLine>
      ))}
      {incompleteComputers.map(computer => {
        const lack = computerNote(computer, locale);
        return lack ? (
          <NoteLine busy={lack.busy} className={className} key={computer.id}>
            {lack.content}
          </NoteLine>
        ) : null;
      })}
      {truncated ? (
        <NoteLine announced={false} className={className}>
          {m.session_list_search_limited({}, { locale })}
        </NoteLine>
      ) : null}
    </>
  );
}
