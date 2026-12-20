import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { useState, type FormEvent } from "react";
import { Pencil } from "@compozy/ui/icons";

import {
  cn,
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldError,
  FieldLabel,
  Input,
} from "@compozy/ui";

import { renameByteLength, SETTINGS_RENAME_MAX_BYTES } from "../lib/rename-limits";

export interface SettingsRenameDialogProps {
  open: boolean;
  eyebrow: string;
  title: string;
  description?: string;
  label: string;
  initialName: string;
  /** Validation message shown when the trimmed name is empty. */
  emptyMessage?: string;
  /** Longest accepted name in UTF-8 bytes; CompozyOS Cloud counts bytes, not characters. */
  maxBytes?: number;
  requestError?: string | null;
  pending?: boolean;
  /** Prefix for `data-testid` attributes on the dialog, input, error, and save button. */
  testId?: string;
  onOpenChange: (open: boolean) => void;
  /** Called when the draft changes, so the owner can clear a stale `requestError`. */
  onNameChange?: () => void;
  onSubmit: (name: string) => void;
}

interface SettingsRenameFormProps extends Omit<
  SettingsRenameDialogProps,
  "open" | "maxBytes" | "pending" | "requestError" | "testId"
> {
  maxBytes: number;
  pending: boolean;
  requestError: string | null;
  testId: string;
}

function SettingsRenameForm({
  eyebrow,
  title,
  description,
  label,
  initialName,
  emptyMessage: providedEmptyMessage,
  maxBytes,
  requestError,
  pending,
  testId,
  onOpenChange,
  onNameChange,
  onSubmit,
}: SettingsRenameFormProps) {
  const locale = useLocale();
  const emptyMessage =
    providedEmptyMessage === undefined
      ? m.settings_forms_enter_a_name({}, { locale })
      : providedEmptyMessage;

  const [name, setName] = useState(initialName);
  const [touched, setTouched] = useState(false);
  const trimmed = name.trim();
  const validationError =
    trimmed.length === 0
      ? emptyMessage
      : renameByteLength(trimmed) > maxBytes
        ? m.settings_forms_use_a_shorter_name_names_can_be_up({ max_bytes: maxBytes }, { locale })
        : null;
  const unchanged = trimmed === initialName.trim();
  const visibleError = (touched ? validationError : null) ?? requestError;
  const canSave = !pending && !validationError && !unchanged;
  const inputId = `${testId}-name`;

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!canSave) return;
    onSubmit(trimmed);
  };

  return (
    <>
      <EntityDialogHeader
        description={description}
        eyebrow={eyebrow}
        icon={Pencil}
        onClose={() => onOpenChange(false)}
        title={title}
      />
      <form onSubmit={submit}>
        <EntityDialogBody>
          <Field data-invalid={Boolean(visibleError)}>
            <FieldLabel htmlFor={inputId}>{label}</FieldLabel>
            <Input
              aria-invalid={Boolean(visibleError)}
              autoFocus
              data-testid={inputId}
              disabled={pending}
              id={inputId}
              onChange={event => {
                setTouched(true);
                setName(event.target.value);
                onNameChange?.();
              }}
              placeholder={initialName}
              value={name}
            />
            {visibleError ? (
              <FieldError data-testid={`${testId}-error`}>{visibleError}</FieldError>
            ) : null}
          </Field>
        </EntityDialogBody>
        <EntityDialogFooter
          cancelDisabled={pending}
          cancelLabel={m.settings_forms_cancel({}, { locale })}
          isSaving={pending}
          onCancel={() => onOpenChange(false)}
          primaryDisabled={!canSave}
          primaryLabel={m.settings_forms_save({}, { locale })}
          primaryTestId={`${testId}-save`}
          primaryType="submit"
        />
      </form>
    </>
  );
}

/**
 * Shared Settings rename dialog for named entities (computers, account devices):
 * trims the draft, enforces the Cloud byte limit, and surfaces server errors inline.
 */
export function SettingsRenameDialog({
  open,
  maxBytes = SETTINGS_RENAME_MAX_BYTES,
  requestError = null,
  pending = false,
  testId = "settings-rename",
  onOpenChange,
  ...formProps
}: SettingsRenameDialogProps) {
  return (
    <Dialog
      onOpenChange={nextOpen => {
        if (pending && !nextOpen) return;
        onOpenChange(nextOpen);
      }}
      open={open}
    >
      <DialogContent
        className={cn(dialogShellClass("sm"), "flex flex-col")}
        data-testid={`${testId}-dialog`}
        showCloseButton={false}
        unframed
      >
        {open ? (
          <SettingsRenameForm
            {...formProps}
            key={formProps.initialName}
            maxBytes={maxBytes}
            onOpenChange={nextOpen => {
              if (pending && !nextOpen) return;
              onOpenChange(nextOpen);
            }}
            pending={pending}
            requestError={requestError}
            testId={testId}
          />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}
