import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { useState, type FormEvent } from "react";
import { Pencil } from "@compozy/ui/icons";

import {
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldError,
  FieldLabel,
  Input,
  Spinner,
} from "@compozy/ui";

import type { SessionPayload } from "../types";

const SESSION_NAME_MAX_CHARACTERS = 64;

/** What the dialog renames: a session, or a subagent (its roster title and child session name). */
export type SessionRenameNoun = "session" | "subagent";

export interface SessionRenameDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  session: Pick<SessionPayload, "id" | "name">;
  /** Defaults to `session`; `subagent` words the title, the error, and the confirm. */
  noun?: SessionRenameNoun;
  isRenaming: boolean;
  requestError?: string | null;
  onConfirm: (name: string) => void;
}

interface SessionRenameFormProps {
  session: Pick<SessionPayload, "id" | "name">;
  noun: SessionRenameNoun;
  isRenaming: boolean;
  requestError: string | null;
  onCancel: () => void;
  onConfirm: (name: string) => void;
}

function SessionRenameForm({
  session,
  noun,
  isRenaming,
  requestError,
  onCancel,
  onConfirm,
}: SessionRenameFormProps) {
  const locale = useLocale();
  const nounLabel =
    noun === "subagent"
      ? m.session_dialogs_rename_subagent_noun({}, { locale })
      : m.session_dialogs_rename_session_noun({}, { locale });

  const [name, setName] = useState(session.name ?? "");
  const normalizedName = name.trim();
  const characterCount = Array.from(normalizedName).length;
  const validationError =
    normalizedName.length === 0
      ? m.session_dialogs_enter_name({ noun: nounLabel }, { locale })
      : characterCount > SESSION_NAME_MAX_CHARACTERS
        ? m.session_dialogs_use_folder_name_max_characters_characters_or_fewer(
            { folder_name_max_characters: SESSION_NAME_MAX_CHARACTERS },
            { locale }
          )
        : null;
  const error = validationError ?? requestError;

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (isRenaming || validationError) return;
    onConfirm(normalizedName);
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <DialogHeader>
        <DialogTitle>
          {m.session_dialogs_rename({}, { locale })} {nounLabel}
        </DialogTitle>
      </DialogHeader>
      <Field data-invalid={Boolean(error)}>
        <FieldLabel htmlFor="session-rename-name">
          {m.session_dialogs_name({}, { locale })}
        </FieldLabel>
        <Input
          id="session-rename-name"
          value={name}
          onChange={event => setName(event.target.value)}
          disabled={isRenaming}
          aria-invalid={Boolean(error)}
          autoFocus
          data-testid="session-rename-name"
        />
        {error ? <FieldError data-testid="session-rename-error">{error}</FieldError> : null}
      </Field>
      <DialogFooter className="gap-2">
        <Button
          type="button"
          variant="ghost"
          onClick={onCancel}
          disabled={isRenaming}
          data-testid="session-rename-cancel"
        >
          {m.session_dialogs_cancel({}, { locale })}
        </Button>
        <Button
          type="submit"
          disabled={isRenaming || Boolean(validationError)}
          data-testid="session-rename-confirm"
        >
          {isRenaming ? (
            <>
              <Spinner className="size-3" />
              {m.session_dialogs_renaming({}, { locale })}
            </>
          ) : (
            <>
              <Pencil className="size-3" />
              {m.session_dialogs_rename({}, { locale })} {nounLabel}
            </>
          )}
        </Button>
      </DialogFooter>
    </form>
  );
}

/** Shared, workspace-scoped rename surface for every user-session entry point. */
export function SessionRenameDialog({
  open,
  onOpenChange,
  session,
  noun = "session",
  isRenaming,
  requestError = null,
  onConfirm,
}: SessionRenameDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={nextOpen => {
        if (isRenaming && !nextOpen) return;
        onOpenChange(nextOpen);
      }}
    >
      <DialogContent
        showCloseButton={!isRenaming}
        className="sm:max-w-md"
        data-testid="session-rename-dialog"
      >
        <SessionRenameForm
          key={`${session.id}:${open ? "open" : "closed"}`}
          session={session}
          noun={noun}
          isRenaming={isRenaming}
          requestError={requestError}
          onCancel={() => onOpenChange(false)}
          onConfirm={onConfirm}
        />
      </DialogContent>
    </Dialog>
  );
}
