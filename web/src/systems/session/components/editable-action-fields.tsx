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

import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";

type Declaration = NonNullable<ComponentToolApprovalStatus["editable"]>[number];

interface ActionField {
  path: string;
  label: string;
  value: string;
  kind?: string;
  list?: boolean;
}

export function actionText(value: unknown): string {
  return typeof value === "string" ? value : (JSON.stringify(value, null, 2) ?? "");
}

// Descend only into branches with declared fields. Keep every other argument visible.
export function actionFields({ input, editable }: ComponentToolApprovalStatus): ActionField[] {
  if (!editable?.length || !input || typeof input !== "object") return [];
  const fields: ActionField[] = [];
  function visit(parent: object, prefix: string, declarations: Declaration[]) {
    for (const [key, value] of Object.entries(parent as Record<string, unknown>)) {
      const path = prefix + "/" + key.replaceAll("~", "~0").replaceAll("/", "~1");
      const field = declarations.find(item => item.path === path);
      const list =
        field?.kind === "email_list" &&
        Array.isArray(value) &&
        value.every(item => typeof item === "string")
          ? value
          : undefined;
      if (field && (list || typeof value === "string")) {
        fields.push({
          ...field,
          list: Boolean(list),
          value: list ? list.join("\n") : actionText(value),
        });
        continue;
      }
      const nested = declarations.filter(item => item.path.startsWith(path + "/"));
      if (nested.length && value && typeof value === "object" && Object.keys(value).length) {
        visit(value, path, nested);
      } else {
        fields.push({ path, label: prefix ? path : key, value: actionText(value) });
      }
    }
  }
  visit(input, "", editable);
  return fields;
}

export function changedFields(fields: ActionField[], edits: Record<string, string>) {
  const changes: Record<string, string | string[]> = {};
  for (const { path, kind, value, list } of fields) {
    const next = edits[path];
    if (!kind || next === undefined || next === value) continue;
    changes[path] = list ? next.split("\n").map(line => line.trim()) : next;
  }
  return changes;
}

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
