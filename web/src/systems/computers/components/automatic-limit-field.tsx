import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState } from "react";

import { Input } from "@compozy/ui";

import { loweredLimitText, MAX_AUTOMATIC_LIMIT, parseAutomaticLimit } from "../lib/agent-capacity";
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
  const inputId = useId();
  const noteId = useId();
  const [draft, setDraft] = useState<string | null>(null);

  const saved = limits.configured > 0 ? String(limits.configured) : "";
  const text = draft ?? saved;
  const invalid = parseAutomaticLimit(text) === null;
  const note = invalid
    ? m.computers_automatic_limit_range(
        { max: MAX_AUTOMATIC_LIMIT.toLocaleString(locale) },
        { locale }
      )
    : loweredLimitText(limits, locale);

  const commit = () => {
    const limit = parseAutomaticLimit(text);
    if (limit === null) return;
    setDraft(null);
    if (limit !== limits.configured) onChange(limit);
  };

  return (
    <div className="flex flex-col items-end gap-1" data-testid={testId}>
      <div className="flex items-center gap-2">
        <label className="text-eyebrow text-muted-foreground" htmlFor={inputId}>
          {m.computers_automatic_limit({}, { locale })}
          <span className="sr-only"> · {computerName}</span>
        </label>
        {editable ? (
          <Input
            aria-describedby={note ? noteId : undefined}
            aria-invalid={invalid || undefined}
            autoComplete="off"
            className="w-16 text-end tabular-nums"
            id={inputId}
            inputMode="numeric"
            onBlur={commit}
            onChange={event => setDraft(event.target.value)}
            onKeyDown={event => {
              if (event.key === "Enter") commit();
              if (event.key === "Escape" && draft !== null) {
                event.stopPropagation();
                setDraft(null);
              }
            }}
            placeholder={limits.calculated.toLocaleString(locale)}
            type="text"
            value={text}
          />
        ) : (
          <output
            aria-describedby={note ? noteId : undefined}
            className="text-eyebrow text-fg tabular-nums"
            id={inputId}
          >
            {limits.configured > 0
              ? limits.configured.toLocaleString(locale)
              : m.computers_automatic_limit_calculated(
                  { limit: limits.calculated.toLocaleString(locale) },
                  { locale }
                )}
          </output>
        )}
      </div>
      {note ? (
        <p
          className={
            invalid
              ? "text-end text-form-hint text-destructive"
              : "text-end text-form-hint text-muted-foreground"
          }
          id={noteId}
          role={invalid ? "alert" : undefined}
        >
          {note}
        </p>
      ) : null}
    </div>
  );
}
