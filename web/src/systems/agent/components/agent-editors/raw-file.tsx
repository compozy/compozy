import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** The one quiet disclosure: the file behind the page, for people who want it. */
import type { ReactNode } from "react";

import { Disclosure, Field, FieldError, Textarea } from "@compozy/ui";

export function RawFile({
  value,
  error,
  defaultOpen = false,
  readOnly = false,
  note,
  onChange,
}: {
  value: string;
  error?: string;
  defaultOpen?: boolean;
  readOnly?: boolean;
  note?: ReactNode;
  onChange: (next: string) => void;
}) {
  const locale = useLocale();

  return (
    <Disclosure
      defaultOpen={defaultOpen}
      label={m.agent_editors_advanced({}, { locale })}
      size="md"
    >
      <Field data-invalid={error ? true : undefined}>
        <Textarea
          aria-invalid={error ? true : undefined}
          aria-label={m.agent_editors_the_file_behind_this_page({}, { locale })}
          className="min-h-72 font-mono text-code-block"
          onChange={event => onChange(event.target.value)}
          readOnly={readOnly}
          value={value}
        />
        {error ? <FieldError>{error}</FieldError> : null}
        {note ? <span className="text-eyebrow text-subtle">{note}</span> : null}
      </Field>
    </Disclosure>
  );
}
