import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState, type FormEvent } from "react";

import {
  Button,
  Checkbox,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Textarea,
} from "@compozy/ui";

import type { CmdPaletteViewAction, CmdPaletteViewForm } from "../lib/cmd-palette-types";

type FormValue = string | boolean | readonly string[];

export function PaletteFormView({
  form,
  onEvent,
  onSubmit,
}: {
  form: CmdPaletteViewForm;
  onEvent?: (handler: string, args: readonly unknown[], controlled: boolean) => void;
  onSubmit: (
    action: CmdPaletteViewAction | undefined,
    values: Readonly<Record<string, FormValue>>
  ) => Promise<void>;
}) {
  const locale = useLocale();
  const [values, setValues] = useState<Record<string, FormValue>>(() => initialValues(form));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [submitError, setSubmitError] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const formRef = useRef<HTMLFormElement | null>(null);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const invalid: Record<string, string> = {};
    for (const field of form.fields) {
      if (field.error) invalid[field.id] = field.error;
      else if (field.required && isEmptyValue(values[field.id]))
        invalid[field.id] = m.shell_required({}, { locale });
    }
    setErrors(invalid);
    const first = form.fields.find(field => invalid[field.id] !== undefined);
    if (first) {
      const fieldContainer = [
        ...(formRef.current?.querySelectorAll<HTMLElement>("[data-field-id]") ?? []),
      ].find(element => element.dataset.fieldId === first.id);
      fieldContainer?.querySelector<HTMLElement>("input, textarea, button")?.focus();
      return;
    }
    setSubmitting(true);
    setSubmitError("");
    try {
      await onSubmit(form.submit ?? undefined, values);
    } catch (error) {
      setSubmitError(
        error instanceof Error
          ? error.message
          : m.shell_the_form_could_not_be_submitted({}, { locale })
      );
    }
    setSubmitting(false);
  };

  return (
    <form
      ref={formRef}
      className="space-y-3 px-3 py-1 wrap-anywhere"
      data-testid="palette-form-view"
      onSubmit={submit}
    >
      {form.fields.map(field => {
        const error = errors[field.id] ?? field.error;
        return (
          <div key={field.id} className="space-y-1.5" data-field-id={field.id}>
            <Label htmlFor={`palette-field-${field.id}`}>{field.label}</Label>
            {renderField(
              field,
              values[field.id],
              Boolean(error),
              value => {
                setValues(current => ({ ...current, [field.id]: value }));
                if (errors[field.id]) {
                  setErrors(current => ({ ...current, [field.id]: "" }));
                }
                if (field.on_change) onEvent?.(field.on_change, [value], true);
              },
              () => {
                if (field.on_blur) onEvent?.(field.on_blur, [], false);
              },
              locale
            )}
            {field.type === "dropdown" && field.options?.length === 0 && field.empty_hint ? (
              <p className="text-small-body text-muted-foreground">{field.empty_hint}</p>
            ) : null}
            {error ? (
              <p className="text-small-body text-destructive" role="alert">
                {error}
              </p>
            ) : null}
          </div>
        );
      })}
      {submitError ? (
        <p
          className="text-small-body text-destructive"
          role="alert"
          data-testid="palette-form-error"
        >
          {submitError}
        </p>
      ) : null}
      <Button
        className="h-auto min-h-control-compact max-w-full py-1.5 whitespace-normal wrap-anywhere"
        disabled={submitting}
        type="submit"
      >
        {submitting
          ? m.shell_submitting({}, { locale })
          : (form.submit?.title ?? m.shell_submit({}, { locale }))}
      </Button>
    </form>
  );
}

function renderField(
  field: CmdPaletteViewForm["fields"][number],
  value: FormValue | undefined,
  invalid: boolean,
  onChange: (value: FormValue) => void,
  onBlur: () => void,
  locale: Locale = getLocale()
) {
  const id = `palette-field-${field.id}`;
  if (field.type === "checkbox") {
    return (
      <Checkbox
        id={id}
        aria-invalid={invalid}
        checked={value === true}
        onCheckedChange={checked => onChange(checked === true)}
        onBlur={onBlur}
      />
    );
  }
  if (field.type === "dropdown") {
    return (
      <Select
        value={typeof value === "string" ? value : ""}
        onValueChange={next => onChange(next ?? "")}
      >
        <SelectTrigger id={id} className="w-full" aria-invalid={invalid} onBlur={onBlur}>
          <SelectValue placeholder={field.placeholder ?? m.shell_select_2({}, { locale })} />
        </SelectTrigger>
        <SelectContent>
          {field.options?.map(option => (
            <SelectItem key={option} value={option}>
              {option}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    );
  }
  if (field.type === "textarea") {
    return (
      <Textarea
        id={id}
        aria-invalid={invalid}
        placeholder={field.placeholder}
        value={typeof value === "string" ? value : ""}
        onChange={event => onChange(event.target.value)}
        onBlur={onBlur}
      />
    );
  }
  if (field.type === "file") {
    return (
      <Input
        id={id}
        type="file"
        aria-invalid={invalid}
        {...(field.directories ? { webkitdirectory: "" } : {})}
        onChange={event => onChange([...(event.target.files ?? [])].map(file => file.name))}
        onBlur={onBlur}
      />
    );
  }
  return (
    <Input
      id={id}
      type={field.type === "password" ? "password" : "text"}
      autoComplete={field.type === "password" ? "new-password" : undefined}
      aria-invalid={invalid}
      placeholder={field.placeholder}
      value={typeof value === "string" ? value : ""}
      onChange={event => onChange(event.target.value)}
      onBlur={onBlur}
    />
  );
}

function initialValues(form: CmdPaletteViewForm): Record<string, FormValue> {
  return Object.fromEntries(
    form.fields.map(field => {
      if (field.type === "checkbox") return [field.id, field.default === true];
      if (field.type === "file") return [field.id, fileDefault(field.default)];
      return [field.id, typeof field.default === "string" ? field.default : ""];
    })
  );
}

function fileDefault(value: unknown): readonly string[] {
  if (typeof value === "string" && value !== "") return [value];
  if (!Array.isArray(value)) return [];
  return value.filter((entry): entry is string => typeof entry === "string");
}

function isEmptyValue(value: FormValue | undefined): boolean {
  return value === undefined || value === "" || (Array.isArray(value) && value.length === 0);
}
