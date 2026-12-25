import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Info } from "@compozy/ui/icons";

import {
  ConfirmDialog,
  Eyebrow,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  Textarea,
  useRelativeTick,
} from "@compozy/ui";

import type { LoopControlAnswer } from "../../lib/loop-node-controls";
import type { LoopNodeLifecycle } from "../../lib/loop-node-lifecycle";
import { loopNodeStateStrip } from "../../lib/loop-node-verb-copy";
import { LOOP_NODE_VERB_ICON_TONE, LOOP_NODE_VERB_ICONS } from "../../lib/loop-node-verb-icons";
import {
  checkLoopRequestFields,
  checkLoopRequestJson,
  isLoopRequestFieldSchema,
  type LoopRequestField,
  loopRequestFields,
  loopRequestFieldKind,
  loopRequestFieldSeed,
} from "../../lib/loop-request-payload";
import { LoopControlAnswerAlert } from "./loop-control-answer-alert";
import { LoopInputCatalogBoundary } from "../input/loop-input-catalogs";
import {
  LoopEntityListValueControl,
  LoopEntityValueControl,
} from "../input/loop-typed-input-control";
import type { LoopEntityKind } from "../../lib/loop-input-kinds";

export interface LoopNodeAmendDialogProps {
  open: boolean;
  node: LoopNodeLifecycle | null;

  originalOutput: unknown;

  outputSchema: unknown;
  isPending?: boolean;

  fieldErrors?: Readonly<Record<string, string>>;
  workspaceId?: string;

  answer?: LoopControlAnswer | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: (input: { payload: Record<string, unknown>; reason: string }) => void;
}

type OpenLoopNodeAmendDialogProps = Omit<LoopNodeAmendDialogProps, "node"> & {
  node: LoopNodeLifecycle;
};

const DIALOG_WIDTH = { className: "sm:max-w-(--width-modal-md)" };
const EDITOR_LABEL_ID = "loop-amend-editor-label";
const ORIGINAL_LABEL_ID = "loop-amend-original-label";

export function LoopNodeAmendDialog({ node, ...props }: LoopNodeAmendDialogProps) {
  if (!node) return null;

  const formKey = [node.nodeId, node.generation, node.revision].join(":");
  return <LoopNodeAmendDialogForm key={formKey} {...props} node={node} />;
}

function LoopNodeAmendDialogForm({
  open,
  node,
  originalOutput,
  outputSchema,
  isPending,
  fieldErrors,
  workspaceId = "",
  answer,
  onOpenChange,
  onConfirm,
}: OpenLoopNodeAmendDialogProps) {
  const locale = useLocale();
  const now = useRelativeTick(`${node.lastEvidenceAt}|${node.nextAttemptAt}`);

  const fields = loopRequestFields(outputSchema);
  const entityKinds = new Set<LoopEntityKind>();
  for (const field of fields) {
    if (field.control.kind === "entity" || field.control.kind === "entity-list") {
      entityKinds.add(field.control.entityKind);
    }
  }
  const structured = isLoopRequestFieldSchema(outputSchema);
  const [values, setValues] = useState(() => loopRequestFieldSeed(fields, originalOutput));
  const [rawPayload, setRawPayload] = useState(() => rawSeed(originalOutput));
  const [reason, setReason] = useState("");
  const check = structured
    ? checkLoopRequestFields(fields, values, locale)
    : checkLoopRequestJson(rawPayload, outputSchema, locale);

  const errors: Record<string, string> = { ...fieldErrors, ...check.errors };
  const disabled = Boolean(isPending);
  return (
    <ConfirmDialog
      cancelLabel={m.loops_cancel_2({}, { locale })}
      confirmButtonProps={{ "data-testid": "loop-amend-confirm", disabled: disabled || !check.ok }}
      confirmLabel={m.loops_amend({}, { locale })}
      contentProps={{ "data-testid": "loop-node-amend-dialog", ...DIALOG_WIDTH }}
      description={m.loops_correct_the_effective_output_the_recorded_original_stays({}, { locale })}
      eyebrow={m.loops_node_2({}, { locale })}
      footNote={
        <>
          <Info aria-hidden="true" />
          <span>{amendMicro(node, locale)}</span>
        </>
      }
      icon={LOOP_NODE_VERB_ICONS.amend}
      iconTone={LOOP_NODE_VERB_ICON_TONE.amend}
      isPending={isPending}
      note={loopNodeStateStrip(node, now, locale)}
      noteTone="info"
      onConfirm={() => onConfirm({ payload: check.payload ?? {}, reason })}
      onOpenChange={onOpenChange}
      open={open}
      title={m.loops_amend_output_2({}, { locale })}
      tone="brand"
      body={
        <>
          {answer ? <LoopControlAnswerAlert answer={answer} /> : null}
          <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(100%,15rem),1fr))] gap-3">
            <section className="flex min-w-0 flex-col gap-1.5">
              <Eyebrow className="text-subtle" id={ORIGINAL_LABEL_ID}>
                {m.loops_original({}, { locale })}
              </Eyebrow>
              <pre
                aria-labelledby={ORIGINAL_LABEL_ID}
                className="max-h-64 overflow-auto rounded-md bg-sunken px-3 py-2.5 font-mono text-mono-id leading-relaxed break-words whitespace-pre-wrap text-subtle focus-visible:shadow-focus-ring focus-visible:outline-none"
                data-testid="loop-amend-original"
                tabIndex={0}
              >
                {readableOutput(originalOutput, locale)}
              </pre>
            </section>
            <section className="flex min-w-0 flex-col gap-1.5">
              <Eyebrow className="text-subtle" id={EDITOR_LABEL_ID}>
                {m.loops_amended({}, { locale })}
              </Eyebrow>
              {structured ? (
                <LoopInputCatalogBoundary
                  workspaceId={workspaceId}
                  needs={{ entities: entityKinds, runtime: false }}
                >
                  <div className="flex min-w-0 flex-col gap-2.5">
                    {fields.map(field => (
                      <AmendField
                        disabled={disabled}
                        error={errors[field.name]}
                        field={field}
                        key={field.name}
                        onChange={next =>
                          setValues(current => ({ ...current, [field.name]: next }))
                        }
                        value={values[field.name] ?? ""}
                      />
                    ))}
                  </div>
                </LoopInputCatalogBoundary>
              ) : (
                <Field data-invalid={errors.payload !== undefined || undefined}>
                  <Textarea
                    aria-invalid={errors.payload !== undefined || undefined}
                    aria-labelledby={EDITOR_LABEL_ID}
                    data-testid="loop-amend-raw-payload"
                    disabled={disabled}
                    id="loop-amend-raw-payload"
                    onChange={event => setRawPayload(event.target.value)}
                    rows={8}
                    value={rawPayload}
                    variant="mono"
                  />
                  {errors.payload ? (
                    <FieldError data-testid="loop-amend-field-error-payload">
                      {errors.payload}
                    </FieldError>
                  ) : null}
                </Field>
              )}
            </section>
          </div>
          <Field>
            <FieldLabel htmlFor="loop-amend-reason">
              {m.loops_reason({}, { locale })}{" "}
              <span className="text-muted-foreground">{m.loops_optional({}, { locale })}</span>
            </FieldLabel>
            <Textarea
              data-testid="loop-amend-reason"
              disabled={disabled}
              id="loop-amend-reason"
              onChange={event => setReason(event.target.value)}
              placeholder={m.loops_why_this_correction({}, { locale })}
              rows={2}
              value={reason}
            />
          </Field>
        </>
      }
    />
  );
}

interface AmendFieldProps {
  field: LoopRequestField;
  value: string;
  error?: string;
  disabled: boolean;
  onChange: (value: string) => void;
}

function AmendField({ field, value, error, disabled, onChange }: AmendFieldProps) {
  const id = `loop-amend-field-${field.name}`;
  return (
    <Field data-invalid={error !== undefined || undefined}>
      <FieldLabel htmlFor={id}>
        {field.name}
        <span className="font-mono text-mono-id text-faint">{loopRequestFieldKind(field)}</span>
      </FieldLabel>
      <AmendFieldControl
        disabled={disabled}
        field={field}
        id={id}
        invalid={error !== undefined}
        onChange={onChange}
        value={value}
      />
      {field.description ? <FieldDescription>{field.description}</FieldDescription> : null}
      {error ? (
        <FieldError data-testid={`loop-amend-field-error-${field.name}`}>{error}</FieldError>
      ) : null}
    </Field>
  );
}

interface AmendFieldControlProps extends Omit<AmendFieldProps, "error"> {
  id: string;
  invalid: boolean;
}

function AmendFieldControl({
  field,
  value,
  invalid,
  disabled,
  id,
  onChange,
}: AmendFieldControlProps) {
  const locale = useLocale();

  const shared = {
    "aria-invalid": invalid || undefined,
    "data-testid": id,
    disabled,
    id,
    required: field.required,
    value,
  };
  if (field.control.kind === "entity") {
    return (
      <LoopEntityValueControl
        controlId={id}
        disabled={disabled}
        invalid={invalid}
        kind={field.control.entityKind}
        onChange={onChange}
        testId={id}
        value={value}
      />
    );
  }
  if (field.control.kind === "entity-list") {
    return (
      <LoopEntityListValueControl
        controlId={id}
        disabled={disabled}
        invalid={invalid}
        kind={field.control.entityKind}
        onChange={onChange}
        testId={id}
        value={value}
      />
    );
  }
  if (field.control.kind === "select") {
    return (
      <NativeSelect {...shared} className="w-full" onChange={event => onChange(event.target.value)}>
        <NativeSelectOption value="">{m.loops_not_set({}, { locale })}</NativeSelectOption>
        {field.control.options.map(option => (
          <NativeSelectOption key={option.token} value={option.token}>
            {option.label}
          </NativeSelectOption>
        ))}
      </NativeSelect>
    );
  }
  if (field.control.kind === "boolean") {
    return (
      <NativeSelect {...shared} className="w-full" onChange={event => onChange(event.target.value)}>
        <NativeSelectOption value="">{m.loops_not_set({}, { locale })}</NativeSelectOption>
        <NativeSelectOption value="true">true</NativeSelectOption>
        <NativeSelectOption value="false">false</NativeSelectOption>
      </NativeSelect>
    );
  }
  if (field.control.kind === "json") {
    return (
      <Textarea
        {...shared}
        onChange={event => onChange(event.target.value)}
        rows={3}
        variant="mono"
      />
    );
  }
  const isNumeric = field.control.kind === "number" || field.control.kind === "integer";
  return (
    <Input
      {...shared}
      inputMode={isNumeric ? "decimal" : undefined}
      onChange={event => onChange(event.target.value)}
      type={isNumeric ? "number" : "text"}
    />
  );
}

function readableOutput(value: unknown, locale = getLocale()): string {
  if (value === undefined || value === null)
    return m.loops_this_cell_recorded_no_output({}, { locale });
  if (typeof value === "object" && !Array.isArray(value)) {
    const entries = Object.entries(value as Record<string, unknown>);
    if (entries.length === 0) return "{}";
    return entries.map(([key, entry]) => `${key}: ${JSON.stringify(entry)}`).join("\n");
  }
  return JSON.stringify(value, null, 2) ?? "";
}

function rawSeed(value: unknown): string {
  if (value === undefined || value === null) return "";
  return JSON.stringify(value, null, 2) ?? "";
}

function amendMicro(node: LoopNodeLifecycle, locale = getLocale()): string {
  return m.loops_round_generation_revision_revision(
    { generation: node.generation, revision: node.revision },
    { locale }
  );
}
