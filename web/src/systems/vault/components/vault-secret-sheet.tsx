import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { KeyRound, X } from "@compozy/ui/icons";

import {
  Button,
  CopyIconButton,
  Eyebrow,
  Input,
  MetadataList,
  Pill,
  Sheet,
  SheetContent,
  Time,
} from "@compozy/ui";

import { vaultSecretTitle } from "../lib/vault-secret-title";
import type { VaultSecret } from "../types";

import { BrowserPolicyNote } from "./vault-security-note";

export interface VaultSecretSheetProps {
  secret: VaultSecret | null;
  open: boolean;
  replaceValue: string;
  replaceIsValid: boolean;
  replaceIsPending: boolean;
  deleteIsDisabled: boolean;
  replaceError: string | null;
  onOpenChange: (open: boolean) => void;
  onReplaceValueChange: (value: string) => void;
  onReplace: () => void;
  onRequestDelete: (secret: VaultSecret) => void;
}

export function VaultSecretSheet({
  secret,
  open,
  replaceValue,
  replaceIsValid,
  replaceIsPending,
  deleteIsDisabled,
  replaceError,
  onOpenChange,
  onReplaceValueChange,
  onReplace,
  onRequestDelete,
}: VaultSecretSheetProps) {
  const locale = useLocale();

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        className="grid w-full grid-rows-[auto_minmax(0,1fr)_auto] gap-0 p-0 sm:max-w-(--width-modal-sm)"
        data-testid="vault-secret-sheet"
        showCloseButton={false}
        side="right"
      >
        {secret ? (
          <>
            <SheetHead onClose={() => onOpenChange(false)} secret={secret} />
            <div className="min-h-0 overflow-y-auto px-5 py-4.5">
              <SheetFacts secret={secret} />
              <SheetValueSection present={secret.present} />
              {secret.namespace === "browser" && <BrowserPolicyNote />}
              <SheetReplaceSection
                error={replaceError}
                isPending={replaceIsPending}
                isValid={replaceIsValid}
                onReplace={onReplace}
                onReplaceValueChange={onReplaceValueChange}
                replaceValue={replaceValue}
              />
            </div>
            <footer
              className="flex flex-wrap items-center justify-between gap-3 border-t border-line-soft px-5 py-3"
              data-testid="vault-secret-sheet-destructive"
            >
              <p className="min-w-0 flex-1 basis-40 text-form-hint leading-snug text-muted-foreground">
                {m.vault_anything_that_uses_this_secret_stops_working({}, { locale })}
              </p>
              <Button
                data-testid="vault-secret-sheet-delete"
                disabled={deleteIsDisabled}
                onClick={() => onRequestDelete(secret)}
                size="sm"
                type="button"
                variant="destructive"
              >
                {m.vault_delete({}, { locale })}
              </Button>
            </footer>
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}

function SheetHead({ secret, onClose }: { secret: VaultSecret; onClose: () => void }) {
  const locale = useLocale();

  return (
    <header className="flex max-h-[35dvh] overflow-y-auto items-start gap-3 border-b border-line px-5 py-4.5">
      <span
        aria-hidden="true"
        className="grid size-9 shrink-0 place-items-center rounded-md bg-surface-2 text-muted-foreground"
      >
        <KeyRound className="size-4" />
      </span>
      <div className="min-w-0 flex-1">
        <h2
          className="wrap-anywhere text-item-title font-medium tracking-tight text-fg"
          data-testid="vault-secret-sheet-title"
          id="vault-secret-sheet-title"
        >
          {vaultSecretTitle(secret.ref)}
        </h2>
        <div className="mt-1 flex min-w-0 items-center gap-1 font-mono text-mono-id text-muted-foreground">
          <span className="min-w-0 wrap-anywhere" data-testid="vault-secret-sheet-ref">
            {secret.ref}
          </span>
          <CopyIconButton
            copiedLabel={m.vault_copied_name({}, { locale })}
            copiedToastLabel={m.vault_secret_name_copied({}, { locale })}
            copyFailedLabel={m.vault_couldnt_copy_name({}, { locale })}
            copyFailedToastLabel={m.vault_couldnt_copy_the_secret_name({}, { locale })}
            copyLabel={m.vault_copy_secret_name({}, { locale })}
            data-testid="vault-secret-sheet-copy"
            value={secret.ref}
          />
        </div>
      </div>
      <Button
        aria-label={m.vault_close({}, { locale })}
        data-testid="vault-secret-sheet-close"
        onClick={onClose}
        size="icon-sm"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" />
      </Button>
    </header>
  );
}

function SheetFacts({ secret }: { secret: VaultSecret }) {
  const locale = useLocale();

  const trimmedKind = secret.kind?.trim();
  const edited = secret.created_at !== secret.updated_at;
  return (
    <MetadataList className="mb-4" data-testid="vault-secret-sheet-facts">
      <MetadataList.Row label={m.vault_updated({}, { locale })}>
        <Time className="text-small-body text-fg" iso={secret.updated_at} />
      </MetadataList.Row>
      {edited ? (
        <MetadataList.Row label={m.vault_created({}, { locale })}>
          <Time className="text-small-body text-fg" iso={secret.created_at} />
        </MetadataList.Row>
      ) : null}
      {trimmedKind ? (
        <MetadataList.Row label={m.vault_label({}, { locale })}>{trimmedKind}</MetadataList.Row>
      ) : null}
    </MetadataList>
  );
}

function SheetValueSection({ present }: { present: boolean }) {
  const locale = useLocale();

  return (
    <section className="mb-4.5" data-testid="vault-secret-sheet-value">
      <Eyebrow className="mb-2.5 text-subtle">{m.vault_value({}, { locale })}</Eyebrow>
      <div className="flex items-center gap-2.5 rounded-lg bg-sunken px-3.5 py-2.5">
        <span aria-hidden="true" className="flex-1 font-mono text-form-input text-faint">
          • • • • • • • •
        </span>
        {present ? (
          <span className="text-small-body text-muted-foreground">
            {m.vault_saved({}, { locale })}
          </span>
        ) : (
          <Pill size="sm" tone="warning">
            {m.vault_missing({}, { locale })}
          </Pill>
        )}
      </div>
    </section>
  );
}

function SheetReplaceSection({
  replaceValue,
  isValid,
  isPending,
  error,
  onReplaceValueChange,
  onReplace,
}: {
  replaceValue: string;
  isValid: boolean;
  isPending: boolean;
  error: string | null;
  onReplaceValueChange: (value: string) => void;
  onReplace: () => void;
}) {
  const locale = useLocale();

  return (
    <section className="mb-4.5" data-testid="vault-secret-sheet-replace">
      <Eyebrow className="mb-2.5 text-subtle">{m.vault_replace_value({}, { locale })}</Eyebrow>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label={m.vault_new_secret_value({}, { locale })}
          autoComplete="off"
          className="min-w-0 flex-1 basis-44 font-mono"
          data-testid="vault-secret-sheet-replace-input"
          onChange={event => onReplaceValueChange(event.target.value)}
          placeholder={m.vault_paste_the_new_value({}, { locale })}
          spellCheck={false}
          type="password"
          value={replaceValue}
        />
        <Button
          className="ms-auto"
          data-testid="vault-secret-sheet-replace-save"
          disabled={!isValid || isPending}
          onClick={onReplace}
          type="button"
          variant="secondary"
        >
          {isPending ? m.vault_saving({}, { locale }) : m.vault_save({}, { locale })}
        </Button>
      </div>
      {error ? (
        <p
          className="mt-1.5 text-form-hint wrap-anywhere text-destructive"
          data-testid="vault-secret-sheet-replace-error"
        >
          {error}
        </p>
      ) : (
        <p className="mt-1.5 text-form-hint leading-normal text-subtle">
          {m.vault_replacing_updates_everything_that_uses_this_secret({}, { locale })}
        </p>
      )}
    </section>
  );
}
