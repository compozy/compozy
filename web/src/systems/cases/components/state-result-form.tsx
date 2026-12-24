/** The confirmation of a statement: its name, an optional note and the work that goes on. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { Button, Textarea } from "@compozy/ui";

import { plural } from "../lib/format";
import { STATEMENT_LABEL } from "../lib/statement";
import type { StatementKind } from "../types";

/** The longest note that the daemon keeps. */
const NOTE_LIMIT = 500;

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

const CONFIRM: Record<StatementKind, Message> = {
  resolved: m.cases_mark_resolved,
  no_action: m.cases_mark_no_action,
};

export function StateResultForm({
  kind,
  note,
  onNote,
  live,
  saving,
  error,
  onConfirm,
  onCancel,
}: {
  kind: StatementKind;
  note: string;
  onNote: (note: string) => void;
  /** Sessions that still work. A statement stops none of them. */
  live: number;
  saving: boolean;
  error: string | null;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const locale = useLocale();
  const noteId = useId();
  return (
    <form
      aria-busy={saving}
      aria-label={STATEMENT_LABEL[kind]({}, { locale })}
      className="flex flex-col gap-2.5"
      onSubmit={event => {
        event.preventDefault();
        onConfirm();
      }}
    >
      <h2 className="m-0 text-small-body font-medium text-fg-strong">
        {STATEMENT_LABEL[kind]({}, { locale })}
      </h2>
      <label className="flex flex-col gap-1 text-xs text-muted-foreground" htmlFor={noteId}>
        {m.cases_result_note({}, { locale })}
        <Textarea
          id={noteId}
          maxLength={NOTE_LIMIT}
          onChange={event => onNote(event.target.value)}
          readOnly={saving}
          rows={3}
          value={note}
        />
      </label>
      {live > 0 ? (
        <p className="m-0 text-small-body text-fg-2">
          {plural(live, m.cases_result_live_one, m.cases_result_live_other, locale)}
        </p>
      ) : null}
      {error ? (
        <p className="m-0 text-small-body text-destructive" role="alert">
          {error}
        </p>
      ) : null}
      <div className="flex flex-wrap justify-end gap-1.5">
        <Button disabled={saving} onClick={onCancel} size="sm" type="button" variant="quiet">
          {m.cases_cancel({}, { locale })}
        </Button>
        <Button disabled={saving} size="sm" type="submit">
          {CONFIRM[kind]({}, { locale })}
        </Button>
      </div>
    </form>
  );
}
