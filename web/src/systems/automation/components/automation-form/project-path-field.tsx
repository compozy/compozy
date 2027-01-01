import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";

import { Field, FieldDescription, FieldError, FieldLabel, Input } from "@compozy/ui";

import { checkPathValid } from "../../lib/automation-precheck";

/** A path in the project. The check and the "File changed" trigger take the same paths. */
export function ProjectPathField({
  id,
  label,
  hint,
  value,
  onChange,
}: {
  id: string;
  label: string;
  hint: string;
  value: string;
  onChange: (value: string) => void;
}) {
  const locale = useLocale();
  const invalid = value !== "" && !checkPathValid(value);
  return (
    <Field data-invalid={invalid || undefined}>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input
        aria-describedby={`${id}-hint`}
        aria-invalid={invalid || undefined}
        className="font-mono text-form-label"
        data-testid={id}
        id={id}
        onChange={event => onChange(event.target.value)}
        placeholder={m.automation_path_example({}, { locale })}
        value={value}
      />
      {invalid ? (
        <FieldError id={`${id}-hint`}>{m.automation_path_invalid({}, { locale })}</FieldError>
      ) : (
        <FieldDescription id={`${id}-hint`}>{hint}</FieldDescription>
      )}
    </Field>
  );
}
