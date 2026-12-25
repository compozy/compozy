import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Spinner,
} from "@compozy/ui";

import { ExtensionInstallSummary } from "./extension-install-dialog";
import type { ExtensionInstallPreview, ExtensionInstallRequest } from "@/systems/extensions";

import type { MarketplaceCatalogListing } from "../types";

import { ExtensionDependencyList } from "./extension-dependency-list";
import {
  blockedExtensionDependencies,
  unmetExtensionDependencies,
} from "./extension-dependency-model";
import { ExtensionInputFields } from "./extension-input-fields";
import { marketplaceTrustSentence } from "./marketplace-ui";
import { useExtensionInputForm } from "./use-extension-input-form";
import type { ExtensionInputDefinitions, ExtensionInputDraft } from "./extension-install-model";

type SummaryDialogProps = {
  open: boolean;
  pending: boolean;
  onConfirm: (draft: ExtensionInputDraft) => void;
  onOpenChange: (open: boolean) => void;
} & (
  | {
      action: "install";
      preview: ExtensionInstallPreview;
      entry: MarketplaceCatalogListing;
      destination: Pick<ExtensionInstallRequest, "scope" | "profile">;
    }
  | { action: "update"; name: string; definitions: ExtensionInputDefinitions }
);

/**
 * Catalog confirmation step. Install keeps the package summary and asks for every declared input;
 * update recovery asks only for the inputs the daemon reported missing. Both submit the same draft
 * through the owning controller, which retries the already-scoped request.
 */
export function ExtensionInstallSummaryDialog(props: SummaryDialogProps) {
  const locale = useLocale();

  const { open, pending, onConfirm, onOpenChange } = props;
  const model = summaryDialogModel(props, locale);
  const { name, definitions, actionLabel } = model;
  const form = useExtensionInputForm(definitions, name);
  const hasInputs = definitions.length > 0;
  // A dependency below its required version refuses even a joint install; Add stays disabled.
  const blocked = model.blockedDependencies > 0;
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="flex max-h-[min(var(--height-modal-md),80vh)] flex-col sm:max-w-(--width-modal-sm)"
        data-testid="extension-install-summary-dialog"
        unframed
      >
        <form
          className="flex min-h-0 flex-1 flex-col"
          onSubmit={event => {
            event.preventDefault();
            if (pending || blocked || !form.valid) return;
            onConfirm(form.draft);
          }}
        >
          <DialogHeader variant="ruled">
            <DialogTitle>
              {actionLabel} {model.title}
            </DialogTitle>
            <DialogDescription>{model.description}</DialogDescription>
          </DialogHeader>
          <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
            {model.preview ? <ExtensionInstallSummary preview={model.preview} /> : null}
            <ExtensionDependencyList dependencies={model.dependencies} />
            {hasInputs ? <ExtensionInputFields disabled={pending} form={form} /> : null}
            {definitions.some(input => input.type === "secret") ? (
              <p className="text-form-hint text-muted-foreground">
                {m.marketplace_secrets_are_stored_in_your_vault_you_can({}, { locale })}
              </p>
            ) : null}
            {model.destination}
          </div>
          <DialogFooter variant="ruled">
            {model.trust}
            <Button
              disabled={pending}
              onClick={() => onOpenChange(false)}
              type="button"
              variant="ghost"
            >
              {m.marketplace_cancel({}, { locale })}
            </Button>
            <Button
              data-testid="extension-install-summary-confirm"
              disabled={pending || blocked || !form.valid}
              type="submit"
            >
              {pending ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
              {pending ? model.pendingLabel : actionLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function summaryDialogModel(props: SummaryDialogProps, locale = getLocale()) {
  if (props.action === "update")
    return {
      name: props.name,
      title: props.name,
      definitions: props.definitions,
      actionLabel: m.marketplace_update({}, { locale }),
      pendingLabel: m.marketplace_updating({}, { locale }),
      description: m.marketplace_provide_the_required_inputs_to_update_this_extension(
        {},
        { locale }
      ),
      preview: null,
      dependencies: [],
      blockedDependencies: 0,
      destination: null,
      trust: null,
    };
  return {
    name: props.preview.name,
    title: props.entry.name,
    definitions: props.preview.inputs,
    // Catalog review confirms Add: install and turn on in one step.
    actionLabel: m.marketplace_add({}, { locale }),
    pendingLabel: m.marketplace_adding({}, { locale }),
    description: props.entry.description,
    preview:
      props.preview.declared_profiles.length > 0 || props.preview.placements.length > 0
        ? props.preview
        : null,
    dependencies: unmetExtensionDependencies(props.preview),
    blockedDependencies: blockedExtensionDependencies(props.preview).length,
    destination: (
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-2 text-small-body">
        <dt className="text-muted-foreground">{m.marketplace_installs_in({}, { locale })}</dt>
        <dd
          className="wrap-anywhere font-medium text-fg"
          data-testid="extension-install-destination"
        >
          {props.destination.scope === "workspace"
            ? m.marketplace_this_project({}, { locale })
            : m.marketplace_all_projects({}, { locale })}
          {" · "}
          {props.destination.profile}
        </dd>
      </dl>
    ),
    trust: (
      <span className="me-auto text-form-hint text-muted-foreground sm:self-center">
        {marketplaceTrustSentence(props.entry, locale)}
      </span>
    ),
  };
}
