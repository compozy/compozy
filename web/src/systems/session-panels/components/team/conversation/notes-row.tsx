import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { Button, Spinner } from "@compozy/ui";
import { ChevronsUpDown } from "@compozy/ui/icons";

import { useHeldNotes } from "../../../hooks/use-held-notes";
import { useTeamPart } from "../../../hooks/use-team-part";
import { authorText, type ConversationTalk } from "../../../lib/team-run/conversation-talk";
import { formatTeamList } from "../../../lib/team-run/format";
import type { TeamPartState } from "../../../lib/team-run/part-types";
import type { TeamMessage, TeamNotes } from "../../../lib/team-run/conversation-types";
import { MessageBubble, type ConversationMoves } from "./message-bubble";

/** Authors in the name of an open row. More names say nothing in one line. */
const AUTHORS = 3;

const NO_NOTES: readonly TeamMessage[] = [];

function countText(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_conversation_notes_one({}, { locale })
    : m.swarm_conversation_notes({ count: count.toLocaleString(locale) }, { locale });
}

function rowText(count: number, notes: readonly TeamMessage[], locale: Locale): string {
  const text = countText(count, locale);
  const authors = [...new Set(notes.map(note => note.from))];
  // The program sends the authors with the notes, so a closed row has only their number.
  if (authors.length === 0 || authors.length > AUTHORS || notes.length < count) return text;
  return m.swarm_conversation_notes_from(
    {
      notes: text,
      names: formatTeamList(
        authors.map(name => authorText(name, locale)),
        locale
      ),
    },
    { locale }
  );
}

function NotesStatus({ part }: { part: TeamPartState<"notes"> }) {
  const locale = useLocale();
  if (part.status === "loading") {
    return (
      <p
        className="m-0 flex items-center gap-2 pl-10 text-meta text-muted-foreground"
        role="status"
      >
        <Spinner aria-hidden="true" className="size-3.5" />
        {m.swarm_conversation_notes_loading({}, { locale })}
      </p>
    );
  }
  if (part.status === "failed") {
    return (
      <div
        className="flex flex-wrap items-center gap-2 pl-10 text-meta text-muted-foreground"
        role="alert"
      >
        {m.swarm_conversation_notes_failed({}, { locale })}
        <Button onClick={part.retry} size="sm" type="button" variant="secondary">
          {m.swarm_conversation_try_again({}, { locale })}
        </Button>
      </div>
    );
  }
  if (!part.more) return null;
  return (
    <Button
      className="ml-7.5 self-start"
      onClick={part.loadMore}
      size="sm"
      type="button"
      variant="quiet"
    >
      {m.swarm_conversation_notes_more({}, { locale })}
    </Button>
  );
}

export interface NotesRowProps {
  notes: TeamNotes;
  open: boolean;
  onToggle: () => void;
  talk: ConversationTalk;
  moves: ConversationMoves;
  opened: number | null;
}

/** The messages between two highlights. The row opens in its place. */
export function NotesRow({ notes, open, onToggle, talk, moves, opened }: NotesRowProps) {
  const locale = useLocale();
  const part = useTeamPart("notes", open ? notes.part : undefined);
  const held = useHeldNotes(part.content);
  const shown = open ? held : NO_NOTES;
  return (
    <div className="flex min-w-0 flex-col gap-4" data-testid="team-notes">
      <Button
        aria-expanded={open}
        className="ml-7.5 max-w-full self-start text-muted-foreground"
        disabled={!notes.part}
        onClick={onToggle}
        size="sm"
        type="button"
        variant="quiet"
      >
        <ChevronsUpDown aria-hidden="true" />
        <span className="truncate">{rowText(notes.count, held, locale)}</span>
      </Button>
      {shown.map((note, index) => (
        <MessageBubble
          above={shown[index - 1]?.number}
          key={note.number}
          message={note}
          moves={moves}
          selected={opened === note.number}
          talk={talk}
        />
      ))}
      {open ? <NotesStatus part={part} /> : null}
    </div>
  );
}
