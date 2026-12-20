import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, Check } from "@compozy/ui/icons";

import {
  ActionResultBanner,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldDescription,
  HelpTip,
  FieldHeader,
  FieldLabel,
  Input,
  MonoId,
  Spinner,
} from "@compozy/ui";

import type { MarketplaceSource } from "../types";
import { previewSummary, type AddMarketplaceFailure } from "./add-marketplace-model";
import { useAddMarketplaceForm } from "./use-add-marketplace-form";

const REF_ID = "add-marketplace-ref";
const NAME_ID = "add-marketplace-name";

export interface AddMarketplaceDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Fires after the daemon registered the source; the dialog closes itself first. */
  onAdded?: (source: MarketplaceSource) => void;
}

/**
 * One field, a check, then Add. The notice restates what the daemon found (name, owner, plugin
 * counts, document path) or exactly why it refused (both checked paths, the suggested name, the
 * extensions retaining a name). The primary is the dialog's one accent and enables only after a
 * successful check of the current reference and name.
 */
export function AddMarketplaceDialog({ open, onOpenChange, onAdded }: AddMarketplaceDialogProps) {
  const locale = useLocale();

  const form = useAddMarketplaceForm({ onOpenChange, onAdded });

  return (
    <Dialog onOpenChange={form.close} open={open}>
      <DialogContent
        className="flex max-h-[min(var(--height-modal-md),80vh)] flex-col sm:max-w-(--width-modal-sm)"
        data-testid="add-marketplace-dialog"
        unframed
      >
        <form
          className="flex min-h-0 flex-1 flex-col"
          onSubmit={event => {
            event.preventDefault();
            form.submit();
          }}
        >
          <DialogHeader variant="ruled">
            <DialogTitle>{m.marketplace_add_a_plugin_marketplace({}, { locale })}</DialogTitle>
            <DialogDescription>
              {m.marketplace_compozyos_reads_its_plugin_list_and_shows_the({}, { locale })}
            </DialogDescription>
          </DialogHeader>

          <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
            <Field data-invalid={form.refInvalid ? true : undefined}>
              <FieldHeader>
                <FieldLabel htmlFor={REF_ID}>
                  {m.marketplace_github_repository_or_folder({}, { locale })}
                </FieldLabel>
                <HelpTip label={m.marketplace_what_the_repository_needs({}, { locale })}>
                  {m.marketplace_the_repository_needs_a({}, { locale })}{" "}
                  <MonoId value="marketplace.json" />{" "}
                  {m.marketplace_at_its_root_or_under({}, { locale })}{" "}
                  <MonoId value=".claude-plugin/" />.
                </HelpTip>
              </FieldHeader>
              <Input
                aria-invalid={form.refInvalid ? true : undefined}
                autoComplete="off"
                autoFocus
                className="font-mono"
                data-testid={REF_ID}
                disabled={form.isPending}
                id={REF_ID}
                onBlur={form.check}
                onChange={form.editRef}
                placeholder={m.marketplace_owner_repo_https_github_com_owner_repo_path(
                  {},
                  { locale }
                )}
                spellCheck={false}
                value={form.draft.ref}
              />
            </Field>

            {form.showNameField ? (
              <Field data-invalid={form.nameInvalid ? true : undefined}>
                <FieldHeader>
                  <FieldLabel htmlFor={NAME_ID}>{m.marketplace_name({}, { locale })}</FieldLabel>
                </FieldHeader>
                <Input
                  aria-describedby={`${NAME_ID}-hint`}
                  aria-invalid={form.nameInvalid ? true : undefined}
                  autoComplete="off"
                  className="font-mono"
                  data-testid={NAME_ID}
                  disabled={form.isPending}
                  id={NAME_ID}
                  onBlur={form.check}
                  onChange={form.editName}
                  placeholder="team-plugins"
                  spellCheck={false}
                  value={form.draft.name}
                />
                <FieldDescription id={`${NAME_ID}-hint`}>
                  {m.marketplace_optional_leave_empty_to_use_the_repository_or({}, { locale })}
                </FieldDescription>
              </Field>
            ) : null}

            {form.checking ? (
              <p
                className="flex items-center gap-2 text-small-body text-subtle"
                data-testid="add-marketplace-checking"
                role="status"
              >
                <Spinner aria-hidden="true" className="size-3.5" />
                {m.marketplace_reading_the_plugin_list({}, { locale })}
              </p>
            ) : null}

            {form.found ? (
              <ActionResultBanner
                data-testid="add-marketplace-found"
                description={
                  <>
                    {m.marketplace_read_from({}, { locale })}{" "}
                    <MonoId value={form.found.document_path} />.
                    {form.found.plugins === 0
                      ? m.marketplace_nothing_will_show_in_the_marketplace_until_this(
                          {},
                          { locale }
                        )
                      : null}
                  </>
                }
                icon={Check}
                title={previewSummary(form.found, locale)}
                tone="success"
              />
            ) : null}

            {form.failure ? (
              <AddMarketplaceFailureNotice
                disabled={form.isPending}
                failure={form.failure}
                onUseSuggestedName={form.useSuggestedName}
              />
            ) : null}
          </div>

          <DialogFooter variant="ruled">
            {form.found ? (
              <span className="mr-auto text-form-hint text-subtle">
                {m.marketplace_refreshes_with_the_catalog({}, { locale })}
              </span>
            ) : null}
            <Button
              data-testid="add-marketplace-cancel"
              disabled={form.isPending}
              onClick={form.cancel}
              type="button"
              variant="ghost"
            >
              {m.marketplace_cancel({}, { locale })}
            </Button>
            <Button data-testid="add-marketplace-submit" disabled={!form.canAdd} type="submit">
              {form.isPending ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
              {form.isPending
                ? m.marketplace_adding({}, { locale })
                : m.marketplace_add_marketplace({}, { locale })}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Plain sentence first, the daemon's code after in micro mono; one action when it proposed one. */
function AddMarketplaceFailureNotice({
  failure,
  disabled,
  onUseSuggestedName,
}: {
  failure: AddMarketplaceFailure;
  disabled: boolean;
  onUseSuggestedName: (name: string) => void;
}) {
  const locale = useLocale();

  const suggested = failure.suggestedName;
  return (
    <ActionResultBanner
      actions={
        suggested ? (
          <Button
            data-testid="add-marketplace-use-suggested"
            disabled={disabled}
            onClick={() => onUseSuggestedName(suggested)}
            size="xs"
            type="button"
            variant="secondary"
          >
            {m.marketplace_use({}, { locale })} {suggested}
          </Button>
        ) : undefined
      }
      data-code={failure.code ?? undefined}
      data-testid="add-marketplace-failure"
      description={
        <>
          {failure.description}
          {failure.code ? (
            <>
              {" "}
              <MonoId className="text-faint" preserveCase value={failure.code} />
            </>
          ) : null}
        </>
      }
      icon={AlertCircle}
      role="alert"
      title={failure.title}
      tone={failure.tone}
    />
  );
}
