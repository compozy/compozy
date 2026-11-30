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

import { SETTINGS_RENAME_MAX_CHARACTERS } from "../lib/rename-limits";

export interface SettingsRenameDialogProps {
  open: boolean;
  eyebrow: string;
  title: string;
  description?: string;
  label: string;
  initialName: string;
  /** Validation message shown when the trimmed name is empty. */
  emptyMessage?: string;
  maxLength?: number;
  requestError?: string | null;
  pending?: boolean;
  /** Prefix for `data-testid` attributes on the dialog, input, error, and save button. */
  testId?: string;
  onOpenChange: (open: boolean) => void;
  onSubmit: (name: string) => void;
}

interface SettingsRenameFormProps extends Omit<
  SettingsRenameDialogProps,
  "open" | "maxLength" | "pending" | "requestError" | "testId"
> {
  maxLength: number;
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
  emptyMessage = "Enter a name.",
  maxLength,
  requestError,
  pending,
  testId,
  onOpenChange,
  onSubmit,
}: SettingsRenameFormProps) {
  const [name, setName] = useState(initialName);
  const [touched, setTouched] = useState(false);
  const trimmed = name.trim();
  const validationError =
    trimmed.length === 0
      ? emptyMessage
      : Array.from(trimmed).length > maxLength
        ? `Use ${maxLength} characters or fewer.`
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
          cancelLabel="Cancel"
          isSaving={pending}
          onCancel={() => onOpenChange(false)}
          primaryDisabled={!canSave}
          primaryLabel="Save"
          primaryTestId={`${testId}-save`}
          primaryType="submit"
        />
      </form>
    </>
  );
}

/**
 * Shared Settings rename dialog for named entities (computers, account devices):
 * trims the draft, enforces a character limit, and surfaces server errors inline.
 */
export function SettingsRenameDialog({
  open,
  maxLength = SETTINGS_RENAME_MAX_CHARACTERS,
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
            maxLength={maxLength}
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
