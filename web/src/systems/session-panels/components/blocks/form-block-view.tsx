import { type Locale } from "@compozy/i18n";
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
import { useId, useState, type ComponentType, type FormEvent } from "react";

import type { RuntimeSelectorValue } from "@/systems/runtime";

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
function panelFieldError(field: PanelField, value: unknown, locale: Locale): string | null {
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

export interface FormRuntimeFieldProps {
  id: string;
  value: unknown;
  disabled: boolean;
  onChange: (next: RuntimeSelectorValue) => void;
}

export interface FormBlockViewProps {
  block: PanelBlock;
  /** Draws a field of the type `runtime`. The caller supplies it, because the real one reads the model catalog. */
  runtimeField: ComponentType<FormRuntimeFieldProps>;
}

interface FieldRowProps {
  field: PanelField;
  id: string;
  value: unknown;
  error: string | undefined;
  disabled: boolean;
  onChange: (next: unknown) => void;
  runtimeField: ComponentType<FormRuntimeFieldProps>;
}

const errorId = ({ id, error }: FieldRowProps) => (error ? `${id}-error` : undefined);

function ToggleField(props: FieldRowProps) {
  const { field, id, value, error, disabled, onChange } = props;
  return (
    <Field data-invalid={error ? true : undefined} orientation="horizontal">
      <FieldContent>
        <FieldLabel htmlFor={id}>{field.label}</FieldLabel>
        {error ? <FieldError id={errorId(props)}>{error}</FieldError> : null}
      </FieldContent>
      <Switch checked={Boolean(value)} disabled={disabled} id={id} onCheckedChange={onChange} />
    </Field>
  );
}

function SelectControl(props: FieldRowProps) {
  const locale = useLocale();
  const { field, id, value, error, disabled, onChange } = props;
  const options = field.options ?? [];
  return (
    <Select
      disabled={disabled}
      items={options.map(option => ({ value: option, label: option }))}
      onValueChange={next => {
        if (next !== null) onChange(next);
      }}
      value={typeof value === "string" ? value : ""}
    >
      <SelectTrigger
        aria-describedby={errorId(props)}
        aria-invalid={error ? true : undefined}
        aria-required={field.required || undefined}
        className="w-full"
        id={id}
      >
        <SelectValue placeholder={m.panels_choose_an_option({}, { locale })} />
      </SelectTrigger>
      <SelectContent>
        {options.map(option => (
          <SelectItem key={option} value={option}>
            {option}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function InputControl(props: FieldRowProps) {
  const { field, id, value, error, disabled, onChange } = props;
  const numeric = field.type === "number";
  return (
    <Input
      aria-describedby={errorId(props)}
      aria-invalid={error ? true : undefined}
      aria-required={field.required || undefined}
      disabled={disabled}
      id={id}
      inputMode={numeric ? "decimal" : undefined}
      onChange={event => onChange(event.target.value)}
      type={numeric ? "number" : "text"}
      value={typeof value === "string" || typeof value === "number" ? value : ""}
    />
  );
}

function FieldControl(props: FieldRowProps) {
  const { field, id, value, disabled, onChange, runtimeField: RuntimeField } = props;
  if (field.type === "select") return <SelectControl {...props} />;
  if (field.type === "runtime")
    return <RuntimeField disabled={disabled} id={id} onChange={onChange} value={value} />;
  return <InputControl {...props} />;
}

function ValueField(props: FieldRowProps) {
  const { field, id, error } = props;
  return (
    <Field data-invalid={error ? true : undefined}>
      <FieldLabel htmlFor={id}>
        <span>{field.label}</span>
        {field.required ? <span className="ml-1 text-micro text-subtle">*</span> : null}
      </FieldLabel>
      <FieldControl {...props} />
      {error ? <FieldError id={errorId(props)}>{error}</FieldError> : null}
    </Field>
  );
}

/** `form`: the five v1 field types; submit runs the bound action with the field values only. */
export function FormBlockView({ block, runtimeField }: FormBlockViewProps) {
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
        const Row = field.type === "toggle" ? ToggleField : ValueField;
        return (
          <Row
            disabled={submitting}
            error={errors[field.id]}
            field={field}
            id={`${baseId}-${field.id}`}
            key={field.id}
            onChange={next => setValue(field, next)}
            runtimeField={runtimeField}
            value={values[field.id]}
          />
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
