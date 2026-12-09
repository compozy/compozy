/**
 * `form` block renderer (`_dx.md` §Block catalog (v1), US-030 AC-3).
 * Supports all five v1 field kinds (`text`, `number`, `select`, `toggle`, `runtime` via
 * real `RuntimeSelector`), inline validation error in place, and submit-in-flight state.
 */
import { AlertCircle } from "@compozy/ui/icons";
import { useState, type FormEvent } from "react";

import {
  Button,
  Field,
  FieldContent,
  FieldDescription,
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
  toast,
} from "@compozy/ui";

import { RuntimeSelector } from "@/systems/runtime/components/runtime-selector/runtime-selector";
import type {
  RuntimeModelOption,
  RuntimeProviderOption,
  RuntimeSelectorValue,
} from "@/systems/runtime/components/runtime-selector/types";

import type { CatalogAction, CatalogFormField } from "./catalog-types";
import { NumberStepperField } from "./number-stepper-field";

const FORM_RUNTIME_PROVIDERS: RuntimeProviderOption[] = [
  { id: "claude", name: "Claude", runtime_provider: "claude", harness: "acp" },
  { id: "codex", name: "Codex", runtime_provider: "codex", harness: "acp" },
];

const FORM_RUNTIME_MODELS: RuntimeModelOption[] = [
  {
    id: "claude-opus-5-5",
    provider: "claude",
    name: "Claude Opus 5.5",
    featured: true,
    efforts: ["low", "medium", "high"],
    default_effort: "medium",
    availability: "live",
    curated: true,
    supports_tools: true,
  },
  {
    id: "gpt-6-astra",
    provider: "codex",
    name: "GPT-6 Astra",
    featured: true,
    efforts: ["low", "medium", "high"],
    default_effort: "medium",
    availability: "live",
    curated: true,
    supports_tools: true,
  },
];

function initialValues(fields: readonly CatalogFormField[]): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const field of fields) out[field.name] = field.value;
  return out;
}

function initialErrors(fields: readonly CatalogFormField[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const field of fields) {
    if (field.error) out[field.name] = field.error;
  }
  return out;
}

function asRuntimeValue(val: unknown): RuntimeSelectorValue {
  if (val && typeof val === "object" && "provider" in val && "model" in val) {
    const rec = val as Partial<RuntimeSelectorValue>;
    return {
      provider: rec.provider ?? "claude",
      model: rec.model ?? "claude-opus-5-5",
      reasoning_effort: rec.reasoning_effort ?? "medium",
    };
  }
  return { provider: "claude", model: "claude-opus-5-5", reasoning_effort: "medium" };
}

export interface FormBlockProps {
  fields: readonly CatalogFormField[];
  submit: { action: CatalogAction };
  submitting?: boolean;
  error?: string;
}

export function FormBlock({
  fields,
  submit,
  submitting: initialSubmitting = false,
  error: formError,
}: FormBlockProps) {
  const [values, setValues] = useState<Record<string, unknown>>(() => initialValues(fields));
  const [errors, setErrors] = useState<Record<string, string>>(() => initialErrors(fields));
  const [submitting, setSubmitting] = useState(initialSubmitting);
  const hasErrors = Object.keys(errors).length > 0;

  const setFieldValue = (field: CatalogFormField, next: unknown) => {
    setValues(prev => ({ ...prev, [field.name]: next }));
    setErrors(prev => {
      const copy = { ...prev };
      if (field.kind === "number" && typeof next === "number") {
        if (
          (field.min !== undefined && next < field.min) ||
          (field.max !== undefined && next > field.max)
        ) {
          copy[field.name] = `Must be between ${field.min ?? 0} and ${field.max ?? 100}.`;
          return copy;
        }
      }
      if (field.required && typeof next === "string" && next.trim().length === 0) {
        copy[field.name] = `${field.label} is required.`;
        return copy;
      }
      delete copy[field.name];
      return copy;
    });
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (submitting) return;
    const nextErrors: Record<string, string> = {};
    for (const field of fields) {
      const val = values[field.name];
      if (field.required && typeof val === "string" && val.trim().length === 0) {
        nextErrors[field.name] = `${field.label} is required.`;
      }
      if (field.kind === "number" && typeof val === "number") {
        if (
          (field.min !== undefined && val < field.min) ||
          (field.max !== undefined && val > field.max)
        ) {
          nextErrors[field.name] = `Must be between ${field.min ?? 0}${field.unit ?? ""} and ${field.max ?? 100}${field.unit ?? ""}.`;
        }
      }
    }
    if (Object.keys(nextErrors).length > 0) {
      setErrors(nextErrors);
      return;
    }
    setSubmitting(true);
    window.setTimeout(() => {
      setSubmitting(false);
      toast(`Saved via ${submit.action.tool}`);
    }, 550);
  };

  return (
    <form
      className="flex min-w-0 flex-col gap-2.5"
      data-slot="catalog-form-block"
      noValidate
      onSubmit={handleSubmit}
    >
      {fields.map(field => {
        const fieldId = `catalog-field-${field.name}`;
        const fieldError = errors[field.name];
        const invalid = Boolean(fieldError);
        const val = values[field.name];

        if (field.kind === "toggle") {
          return (
            <Field data-invalid={invalid || undefined} key={field.name} orientation="horizontal">
              <FieldContent>
                <FieldLabel htmlFor={fieldId}>{field.label}</FieldLabel>
                {field.hint ? <FieldDescription>{field.hint}</FieldDescription> : null}
                {fieldError ? <FieldError>{fieldError}</FieldError> : null}
              </FieldContent>
              <Switch
                checked={Boolean(val)}
                disabled={submitting}
                id={fieldId}
                onCheckedChange={checked => setFieldValue(field, checked)}
              />
            </Field>
          );
        }

        return (
          <Field data-invalid={invalid || undefined} key={field.name}>
            <FieldLabel htmlFor={fieldId}>
              <span>{field.label}</span>
              {field.required ? <span className="ml-1 text-micro text-subtle">*</span> : null}
            </FieldLabel>

            {field.kind === "text" ? (
              <Input
                aria-invalid={invalid || undefined}
                disabled={submitting}
                id={fieldId}
                onChange={event => setFieldValue(field, event.target.value)}
                placeholder={field.placeholder}
                value={typeof val === "string" ? val : ""}
              />
            ) : field.kind === "number" ? (
              <NumberStepperField
                disabled={submitting}
                id={fieldId}
                invalid={invalid}
                max={field.max}
                min={field.min}
                onChange={next => setFieldValue(field, next)}
                step={field.step}
                unit={field.unit}
                value={typeof val === "number" ? val : 0}
              />
            ) : field.kind === "select" ? (
              <Select
                disabled={submitting}
                items={(field.options ?? []).map(opt => ({ value: opt.value, label: opt.label }))}
                onValueChange={next => {
                  if (next !== null) setFieldValue(field, next);
                }}
                value={typeof val === "string" ? val : (field.options?.[0]?.value ?? "")}
              >
                <SelectTrigger aria-invalid={invalid || undefined} className="w-full" id={fieldId}>
                  <SelectValue placeholder={field.placeholder ?? "Choose an option"} />
                </SelectTrigger>
                <SelectContent>
                  {(field.options ?? []).map(opt => (
                    <SelectItem key={opt.value} value={opt.value}>
                      {opt.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <RuntimeSelector
                disabled={submitting}
                models={FORM_RUNTIME_MODELS}
                onChange={next => setFieldValue(field, next)}
                providers={FORM_RUNTIME_PROVIDERS}
                triggerId={fieldId}
                value={asRuntimeValue(val)}
              />
            )}

            {fieldError ? (
              <FieldError>{fieldError}</FieldError>
            ) : field.hint ? (
              <FieldDescription>{field.hint}</FieldDescription>
            ) : null}
          </Field>
        );
      })}

      {formError ? (
        <div
          className="flex items-start gap-2 border-b border-line py-2 text-meta text-destructive"
          role="alert"
        >
          <AlertCircle aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
          <span>{formError}</span>
        </div>
      ) : null}

      <div className="flex items-center justify-end gap-2 border-t border-line pt-2.5">
        {submitting ? (
          <Button
            onClick={() => setSubmitting(false)}
            size="sm"
            type="button"
            variant="quiet"
          >
            Cancel
          </Button>
        ) : null}
        <Button
          aria-busy={submitting || undefined}
          disabled={submitting || hasErrors}
          size="sm"
          type="submit"
          variant="primary"
        >
          {submitting ? <Spinner className="size-3.5" /> : null}
          <span>{submitting ? "Saving changes…" : submit.action.label}</span>
        </Button>
      </div>
    </form>
  );
}
