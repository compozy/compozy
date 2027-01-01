import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { cn, Input } from "@compozy/ui";

import {
  useAutomaticLimitDraft,
  type AutomaticLimitDraft,
} from "../hooks/use-automatic-limit-draft";
import { loweredLimitText, MAX_AUTOMATIC_LIMIT } from "../lib/agent-capacity";
import type { HostLimitsResponse } from "../types";

export interface AutomaticLimitFieldProps {
  computerName: string;
  limits: HostLimitsResponse;
  /** False when this device cannot change the settings of the computer. */
  editable: boolean;
  /** Receives 0 for the calculated limit. */
  onChange: (limit: number) => void;
  testId?: string;
}

/**
 * The automatic limit of one computer. The field is empty while the computer calculates the limit,
 * and the placeholder shows the calculated number. A computer that another device owns shows text.
 */
export function AutomaticLimitField({
  computerName,
  limits,
  editable,
  onChange,
  testId,
}: AutomaticLimitFieldProps) {
  const locale = useLocale();
  const controlId = useId();
  const noteId = useId();
  const draft = useAutomaticLimitDraft(limits.configured, onChange);

  const note = draft.invalid
    ? m.computers_automatic_limit_range(
        { max: MAX_AUTOMATIC_LIMIT.toLocaleString(locale) },
        { locale }
      )
    : loweredLimitText(limits, locale);
  const control = { id: controlId, describedBy: note ? noteId : undefined, limits };

  return (
    <div className="flex flex-col items-end gap-1" data-testid={testId}>
      <div className="flex items-center gap-2">
        <label className="text-eyebrow text-muted-foreground" htmlFor={controlId}>
          {m.computers_automatic_limit({}, { locale })}{" "}
          <span className="sr-only">· {computerName}</span>
        </label>
        {editable ? (
          <AutomaticLimitInput {...control} draft={draft} />
        ) : (
          <AutomaticLimitValue {...control} />
        )}
      </div>
      {note ? <AutomaticLimitNote id={noteId} invalid={draft.invalid} text={note} /> : null}
    </div>
  );
}

interface AutomaticLimitControlProps {
  id: string;
  describedBy: string | undefined;
  limits: HostLimitsResponse;
}

function AutomaticLimitInput({
  id,
  describedBy,
  limits,
  draft,
}: AutomaticLimitControlProps & { draft: AutomaticLimitDraft }) {
  const locale = useLocale();
  return (
    <Input
      aria-describedby={describedBy}
      aria-invalid={draft.invalid || undefined}
      autoComplete="off"
      className="w-16 text-end tabular-nums"
      id={id}
      inputMode="numeric"
      onBlur={draft.commit}
      onChange={event => draft.edit(event.target.value)}
      onKeyDown={event => {
        if (event.key === "Enter") draft.commit();
        if (event.key === "Escape" && draft.edited) {
          event.stopPropagation();
          draft.discard();
        }
      }}
      placeholder={limits.calculated.toLocaleString(locale)}
      type="text"
      value={draft.text}
    />
  );
}

/** The limit of a computer that this device cannot change. */
function AutomaticLimitValue({ id, describedBy, limits }: AutomaticLimitControlProps) {
  const locale = useLocale();
  return (
    <output aria-describedby={describedBy} className="text-eyebrow text-fg tabular-nums" id={id}>
      {limits.configured > 0
        ? limits.configured.toLocaleString(locale)
        : m.computers_automatic_limit_calculated(
            { limit: limits.calculated.toLocaleString(locale) },
            { locale }
          )}
    </output>
  );
}

function AutomaticLimitNote({ id, invalid, text }: { id: string; invalid: boolean; text: string }) {
  return (
    <p
      className={cn(
        "text-end text-form-hint",
        invalid ? "text-destructive" : "text-muted-foreground"
      )}
      id={id}
      role={invalid ? "alert" : undefined}
    >
      {text}
    </p>
  );
}
