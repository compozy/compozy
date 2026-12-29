import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import {
  Dock,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  Input,
  Textarea,
} from "@compozy/ui";
import { useId, type ChangeEvent } from "react";

import type { ActionField } from "../lib/held-action-fields";

interface EditableActionFieldsProps {
  fields: ActionField[];
  edits?: Record<string, string>;
  fieldErrors?: Record<string, string>;
  disabled?: boolean;
  onChange?: (event: { path: string; value: string }) => void;
}

export function EditableActionFields({
  fields,
  edits,
  fieldErrors,
  disabled,
  onChange,
}: EditableActionFieldsProps) {
  const id = useId();
  const locale = useLocale();
  return (
    <Dock.Body className="flex flex-col gap-3">
      {fields.map(({ path, label, value, kind, list }, index) => {
        if (!edits || !kind) {
          return (
            <div key={path}>
              <Dock.Meta className="mt-0">{label}</Dock.Meta>
              <div className="text-small-body whitespace-pre-wrap">{value}</div>
            </div>
          );
        }
        const inputId = id + "-" + index;
        const invalid = Boolean(fieldErrors?.[path]);
        const props = {
          id: inputId,
          value: edits[path] ?? value,
          disabled,
          "aria-invalid": invalid,
          "aria-describedby": invalid ? inputId + "-error" : list ? inputId + "-hint" : undefined,
          onChange: (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
            onChange?.({ path, value: event.currentTarget.value }),
        };
        return (
          <Field key={path} data-invalid={invalid}>
            <FieldLabel htmlFor={inputId}>{label}</FieldLabel>
            {kind === "multiline" || list ? <Textarea {...props} /> : <Input {...props} />}
            {list ? (
              <FieldDescription id={inputId + "-hint"}>
                {m.transcript_cards_held_addresses({}, { locale })}
              </FieldDescription>
            ) : null}
            {invalid ? (
              <FieldError role="status" id={inputId + "-error"}>
                {kind === "email_list"
                  ? m.transcript_cards_held_check_address({}, { locale })
                  : m.transcript_cards_held_check_field({}, { locale })}
              </FieldError>
            ) : null}
          </Field>
        );
      })}
    </Dock.Body>
  );
}
