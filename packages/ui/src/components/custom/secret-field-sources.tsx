"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { Plus } from "../../icons";
import { DIALOG_TOUCH_TARGET_CLASS } from "../../lib/dialog-shell";
import { hasKeyModifier } from "../../lib/key-modifier";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { FieldError } from "../field";
import { Input } from "../input";
import { Spinner } from "../spinner";
import { Eyebrow } from "./eyebrow";
import { Pill } from "./pill";
import { RadioCard } from "./radio-card";

/** An existing stored secret reference this field can bind instead of a typed value. */
export interface SecretFieldSource {
  ref: string;
  /** Whether the store still holds a value for this reference. */
  present: boolean;
}

/** Inline creation of a new stored reference, without leaving the editor. */
export interface SecretFieldSourceCreate {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Reference the new secret will be stored under. */
  ref: string;
  value: string;
  onValueChange: (next: string) => void;
  onSubmit: () => void;
  pending?: boolean;
  error?: React.ReactNode;
  /** Runtime-truthful action label, e.g. `Create Vault secret`. */
  openLabel?: React.ReactNode;
  /** Accessible name for the inline create input. */
  valueLabel?: string;
}

/** Binding a field to the secret store rather than to a typed plaintext value. */
export interface SecretFieldBinding {
  sources: ReadonlyArray<SecretFieldSource>;
  selectedRef: string;
  onSelectRef: (ref: string) => void;
  loading?: boolean;
  error?: React.ReactNode;
  /** Copy shown when the store holds no candidate references. */
  emptyLabel?: React.ReactNode;
  /** Badge describing the reference namespace being listed. */
  namespaceLabel?: React.ReactNode;
  create?: SecretFieldSourceCreate;
}

interface SecretFieldSourcesProps {
  binding: SecretFieldBinding;
  fieldLabel: string;
  testId?: string;
  createTestId?: string;
}

/** Roving-focus target for an arrow/Home/End key, or `null` when the key is not a move. */
function nextSourceIndex(key: string, currentIndex: number, count: number): number | null {
  switch (key) {
    case "ArrowDown":
    case "ArrowRight":
      return (currentIndex + 1) % count;
    case "ArrowUp":
    case "ArrowLeft":
      return (currentIndex - 1 + count) % count;
    case "Home":
      return 0;
    case "End":
      return count - 1;
    default:
      return null;
  }
}

function SecretFieldCreateForm({
  create,
  fieldLabel,
  createTestId,
}: {
  create: SecretFieldSourceCreate;
  fieldLabel: string;
  createTestId?: string;
}) {
  const locale = useLocale();
  return (
    <div className="flex flex-col gap-2">
      <Eyebrow className="text-muted-foreground">
        {m.ui_controls_create_inline({}, { locale })}
      </Eyebrow>
      <code className="break-all font-mono text-form-hint text-muted-foreground">{create.ref}</code>
      <Input
        aria-label={
          create.valueLabel ?? m.ui_controls_new_stored_value_for({ fieldLabel }, { locale })
        }
        autoComplete="new-password"
        onChange={event => create.onValueChange(event.target.value)}
        placeholder={m.ui_controls_secret_value({}, { locale })}
        type="password"
        value={create.value}
      />
      {create.error ? (
        <p className="text-small-body wrap-anywhere text-destructive" role="alert">
          {create.error}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          data-testid={createTestId}
          className={DIALOG_TOUCH_TARGET_CLASS}
          disabled={create.pending || create.value.trim() === ""}
          onClick={create.onSubmit}
          size="sm"
          type="button"
          variant="neutral"
        >
          {create.pending ? <Spinner aria-hidden="true" className="size-3" /> : null}
          {create.pending
            ? m.ui_controls_creating({}, { locale })
            : m.ui_controls_create_secret({}, { locale })}
        </Button>
        <Button
          className={DIALOG_TOUCH_TARGET_CLASS}
          disabled={create.pending}
          onClick={() => create.onOpenChange(false)}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.ui_controls_cancel({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

function SecretFieldSourceList({
  binding,
  fieldLabel,
}: {
  binding: SecretFieldBinding;
  fieldLabel: string;
}) {
  const locale = useLocale();
  const selectableSources = binding.sources.filter(source => source.present);
  const rovingRef = selectableSources.some(source => source.ref === binding.selectedRef)
    ? binding.selectedRef
    : selectableSources[0]?.ref;

  const handleSourceKeyDown = (
    event: React.KeyboardEvent<HTMLButtonElement>,
    sourceRef: string
  ) => {
    if (hasKeyModifier(event)) return;
    const currentIndex = selectableSources.findIndex(source => source.ref === sourceRef);
    if (currentIndex === -1) return;

    const nextIndex = nextSourceIndex(event.key, currentIndex, selectableSources.length);
    if (nextIndex === null) return;

    const nextSource = selectableSources[nextIndex];
    if (!nextSource) return;

    event.preventDefault();
    binding.onSelectRef(nextSource.ref);
    const group = event.currentTarget.closest('[role="radiogroup"]');
    const radios = group?.querySelectorAll<HTMLButtonElement>('[role="radio"]:not(:disabled)');
    radios?.[nextIndex]?.focus();
  };

  return (
    <div
      aria-label={m.ui_controls_stored_references({ fieldLabel }, { locale })}
      className="grid gap-1.5"
      role="radiogroup"
    >
      {binding.sources.map(source => (
        <RadioCard
          badge={
            <Pill mono size="xs" tone={source.present ? "success" : "destructive"}>
              {source.present
                ? m.ui_controls_present({}, { locale })
                : m.ui_controls_missing({}, { locale })}
            </Pill>
          }
          className={cn(
            "gap-0 border border-line bg-card px-2.5 py-2 data-[selected]:border-line-strong data-[selected]:bg-selected",
            DIALOG_TOUCH_TARGET_CLASS
          )}
          disabled={!source.present}
          key={source.ref}
          onKeyDown={event => handleSourceKeyDown(event, source.ref)}
          onSelect={() => binding.onSelectRef(source.ref)}
          selected={binding.selectedRef === source.ref}
          tabIndex={source.ref === rovingRef ? 0 : -1}
          title={
            <code className="block break-all font-mono text-mono-id font-normal leading-snug tracking-normal text-fg">
              {source.ref}
            </code>
          }
          titleClassName="overflow-visible whitespace-normal font-normal tracking-normal"
        />
      ))}
    </div>
  );
}

function SecretFieldSourcePicker({
  binding,
  fieldLabel,
}: {
  binding: SecretFieldBinding;
  fieldLabel: string;
}) {
  const locale = useLocale();
  const { create } = binding;
  const isEmpty = !binding.loading && !binding.error && binding.sources.length === 0;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Eyebrow className="text-muted-foreground">
          {m.ui_controls_choose_existing_secret({}, { locale })}
        </Eyebrow>
        {binding.namespaceLabel ? (
          <Pill className="ms-auto" mono size="xs">
            {binding.namespaceLabel}
          </Pill>
        ) : null}
      </div>
      {isEmpty ? (
        <p className="text-small-body text-muted-foreground">
          {binding.emptyLabel ?? m.ui_controls_no_stored_secrets_yet({}, { locale })}
        </p>
      ) : null}
      {binding.sources.length > 0 ? (
        <SecretFieldSourceList binding={binding} fieldLabel={fieldLabel} />
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <p className="me-auto text-form-hint text-muted-foreground">
          {m.ui_controls_values_stay_hidden({}, { locale })}
        </p>
        {create ? (
          <Button
            className={DIALOG_TOUCH_TARGET_CLASS}
            onClick={() => create.onOpenChange(true)}
            size="sm"
            type="button"
            variant="outline"
          >
            <Plus aria-hidden="true" className="size-3" />
            {create.openLabel ?? m.ui_controls_create_secret({}, { locale })}
          </Button>
        ) : null}
      </div>
    </>
  );
}

/**
 * Store-reference picker for `SecretField`. Values are never read back — the
 * list carries presence only, and a missing reference cannot be selected.
 */
function SecretFieldSources({
  binding,
  fieldLabel,
  testId,
  createTestId,
}: SecretFieldSourcesProps) {
  const locale = useLocale();
  const { create } = binding;
  return (
    <div
      className="flex flex-col gap-2.5 rounded-md bg-sunken px-3 py-3"
      data-slot="secret-field-sources"
      data-testid={testId}
    >
      {binding.loading ? (
        <div
          className="flex items-center gap-2 text-small-body text-muted-foreground"
          role="status"
        >
          <Spinner aria-hidden="true" className="size-3" />
          {m.ui_controls_loading_stored_references({}, { locale })}
        </div>
      ) : null}
      {binding.error ? <FieldError>{binding.error}</FieldError> : null}
      {create?.open ? (
        <SecretFieldCreateForm
          create={create}
          createTestId={createTestId}
          fieldLabel={fieldLabel}
        />
      ) : (
        <SecretFieldSourcePicker binding={binding} fieldLabel={fieldLabel} />
      )}
    </div>
  );
}

export { SecretFieldSources };
