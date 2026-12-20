import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Field,
  FieldContent,
  FieldError,
  FieldLabel,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Spinner,
  Switch,
} from "@compozy/ui";
import { useId, useState, type FormEvent } from "react";

import { RuntimeSelector, type RuntimeSelectorValue } from "@/systems/runtime";
import { useSettingsRuntimeCatalog } from "@/systems/settings";

import type { PanelBlock, PanelField } from "../../types";
import { PanelActionNote } from "./panel-action-button";
import { usePanelActionStatus } from "../../hooks/use-panel-action-status";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";

type FieldValues = Record<string, unknown>;

function initialValue(field: PanelField): unknown {
  if (field.default !== undefined && field.default !== null) return field.default;
  if (field.type === "toggle") return false;
  if (field.type === "select") return field.options?.[0] ?? "";
  if (field.type === "number") return "";
  if (field.type === "runtime") return null;
  return "";
}

/** The first problem of one field, or null. The daemon checks the same rules again. */
function panelFieldError(
  field: PanelField,
  value: unknown,
  locale: Locale = getLocale()
): string | null {
  const empty = value === "" || value === null || value === undefined;
  if (field.required && empty)
    return m.panels_label_is_required({ label: field.label }, { locale });
  if (empty) return null;
  if (field.type === "number" && !Number.isFinite(Number(value)))
    return m.panels_enter_a_number({}, { locale });
  if (field.type === "select" && !(field.options ?? []).includes(String(value))) {
    return m.panels_choose_one_of_the_options({}, { locale });
  }
  return null;
}

/** The submitted field values: numbers as numbers, empty optional fields left out. */
function panelFieldValues(fields: readonly PanelField[], values: FieldValues): FieldValues {
  const out: FieldValues = {};
  for (const field of fields) {
    const value = values[field.id];
    if (value === "" || value === null || value === undefined) continue;
    out[field.id] = field.type === "number" ? Number(value) : value;
  }
  return out;
}

function RuntimeField({
  id,
  value,
  disabled,
  onChange,
}: {
  id: string;
  value: unknown;
  disabled: boolean;
  onChange: (next: RuntimeSelectorValue) => void;
}) {
  const catalog = useSettingsRuntimeCatalog();
  const current: RuntimeSelectorValue =
    value && typeof value === "object"
      ? {
          provider: "",
          model: "",
          reasoning_effort: "",
          ...(value as Partial<RuntimeSelectorValue>),
        }
      : { provider: "", model: "", reasoning_effort: "" };
  return (
    <RuntimeSelector
      disabled={disabled}
      loading={catalog.loading}
      models={catalog.models}
      onChange={onChange}
      providers={catalog.providers}
      triggerId={id}
      value={current}
    />
  );
}

/** `form`: the five v1 field types; submit runs the bound action with the field values only. */
export function FormBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { runAction, renderBlocks } = usePanelBlockHost();
  const baseId = useId();
  const fields = block.fields ?? [];
  const submit = block.submit?.action;
  const status = usePanelActionStatus(submit?.id ?? "");
  const submitting = status?.status === "running";
  const [values, setValues] = useState<FieldValues>(() =>
    Object.fromEntries(fields.map(field => [field.id, initialValue(field)]))
  );
  const [errors, setErrors] = useState<Record<string, string>>({});

  const setValue = (field: PanelField, value: unknown) => {
    setValues(previous => ({ ...previous, [field.id]: value }));
    setErrors(previous => {
      if (!(field.id in previous)) return previous;
      const rest = { ...previous };
      delete rest[field.id];
      return rest;
    });
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!submit || submitting) return;
    const next: Record<string, string> = {};
    for (const field of fields) {
      const problem = panelFieldError(field, values[field.id], locale);
      if (problem) next[field.id] = problem;
    }
    setErrors(next);
    if (Object.keys(next).length > 0) return;
    void runAction(submit, { fields: panelFieldValues(fields, values) });
  };

  return (
    <form
      className="flex min-w-0 flex-col gap-2.5 wrap-anywhere"
      data-slot="panel-form-block"
      noValidate
      onSubmit={onSubmit}
    >
      {fields.map(field => {
        const id = `${baseId}-${field.id}`;
        const error = errors[field.id];
        const errorId = error ? `${id}-error` : undefined;
        const value = values[field.id];
        if (field.type === "toggle") {
          return (
            <Field data-invalid={error ? true : undefined} key={field.id} orientation="horizontal">
              <FieldContent>
                <FieldLabel htmlFor={id}>{field.label}</FieldLabel>
                {error ? <FieldError id={errorId}>{error}</FieldError> : null}
              </FieldContent>
              <Switch
                checked={Boolean(value)}
                disabled={submitting}
                id={id}
                onCheckedChange={checked => setValue(field, checked)}
              />
            </Field>
          );
        }
        return (
          <Field data-invalid={error ? true : undefined} key={field.id}>
            <FieldLabel htmlFor={id}>
              <span>{field.label}</span>
              {field.required ? <span className="ml-1 text-micro text-subtle">*</span> : null}
            </FieldLabel>
            {field.type === "select" ? (
              <Select
                disabled={submitting}
                items={(field.options ?? []).map(option => ({ value: option, label: option }))}
                onValueChange={next => {
                  if (next !== null) setValue(field, next);
                }}
                value={typeof value === "string" ? value : ""}
              >
                <SelectTrigger
                  aria-describedby={errorId}
                  aria-invalid={error ? true : undefined}
                  aria-required={field.required || undefined}
                  className="w-full"
                  id={id}
                >
                  <SelectValue placeholder={m.panels_choose_an_option({}, { locale })} />
                </SelectTrigger>
                <SelectContent>
                  {(field.options ?? []).map(option => (
                    <SelectItem key={option} value={option}>
                      {option}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : field.type === "runtime" ? (
              <RuntimeField
                disabled={submitting}
                id={id}
                onChange={next => setValue(field, next)}
                value={value}
              />
            ) : (
              <Input
                aria-describedby={errorId}
                aria-invalid={error ? true : undefined}
                aria-required={field.required || undefined}
                disabled={submitting}
                id={id}
                inputMode={field.type === "number" ? "decimal" : undefined}
                onChange={event => setValue(field, event.target.value)}
                type={field.type === "number" ? "number" : "text"}
                value={typeof value === "string" || typeof value === "number" ? value : ""}
              />
            )}
            {error ? <FieldError id={errorId}>{error}</FieldError> : null}
          </Field>
        );
      })}
      {submit ? (
        <div className="flex flex-col items-end gap-1 border-t border-line pt-2.5">
          <Button
            aria-busy={submitting || undefined}
            className="h-auto min-h-button-sm max-w-full py-1 wrap-anywhere whitespace-normal"
            data-testid={`panel-action-${submit.id}`}
            disabled={submitting || status?.status === "denied"}
            size="sm"
            type="submit"
            variant="primary"
          >
            {submitting ? <Spinner className="size-3.5" /> : null}
            <span>{submit.label}</span>
          </Button>
          <PanelActionNote actionId={submit.id} />
        </div>
      ) : null}
      {renderBlocks(block.blocks)}
    </form>
  );
}
