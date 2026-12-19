import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle } from "@compozy/ui/icons";

import { ConfirmDialog, Spinner } from "@compozy/ui";

import type { MarketplaceCatalogListing } from "../types";
import { MarketplaceTrustWarningList } from "./marketplace-trust-warning-list";

type ExtensionTrustWarning = NonNullable<
  NonNullable<MarketplaceCatalogListing["trust"]>["warnings"]
>[number];

const NO_WARNINGS: readonly ExtensionTrustWarning[] = [];

interface ExtensionTrustDialogProps {
  /** Extension identity being consented to — a catalog entry name or a source-union ref. */
  name: string;
  action: "install" | "update";
  description?: string;
  error?: string | null;
  open: boolean;
  pending?: boolean;
  warnings?: readonly ExtensionTrustWarning[];
  onConfirm: () => void;
  onOpenChange: (open: boolean) => void;
}

/** The single explicit-consent gate for every unverified extension install or update. */
function ExtensionTrustDialog({
  name,
  action,
  description,
  error,
  open,
  pending = false,
  warnings = NO_WARNINGS,
  onConfirm,
  onOpenChange,
}: ExtensionTrustDialogProps) {
  const locale = useLocale();

  const updating = action === "update";
  const actionLabel = updating
    ? m.marketplace_update({}, { locale })
    : m.marketplace_install({}, { locale });
  return (
    <ConfirmDialog
      body={
        warnings.length > 0 ? (
          <MarketplaceTrustWarningList items={warnings} />
        ) : (
          <p className="text-small-body text-muted-foreground">
            {m.marketplace_there_are_no_specific_warnings_check_where_it({}, { locale })}
          </p>
        )
      }
      bodyProps={{ className: "max-h-[min(60vh,32rem)] overflow-y-auto" }}
      cancelButtonProps={{ disabled: pending }}
      cancelLabel={m.marketplace_cancel({}, { locale })}
      confirmButtonProps={{ "data-testid": "extension-trust-confirm" }}
      confirmLabel={
        pending ? (
          <>
            <Spinner aria-hidden="true" className="size-3.5" />
            {actionLabel}…
          </>
        ) : (
          m.marketplace_actionlabel_anyway({ actionLabel }, { locale })
        )
      }
      contentProps={{
        className: "sm:max-w-(--width-modal-sm)",
        "data-testid": "extension-trust-dialog",
      }}
      description={
        description ??
        m.marketplace_this_extension_isnt_verified_review_the_warnings_before(
          {
            value: updating
              ? m.marketplace_updating_3({}, { locale })
              : m.marketplace_installing({}, { locale }),
          },
          { locale }
        )
      }
      error={error || undefined}
      icon={AlertTriangle}
      isPending={pending}
      onConfirm={onConfirm}
      onOpenChange={onOpenChange}
      open={open}
      title={m.marketplace_actionlabel_name({ actionLabel, name }, { locale })}
      tone="warning"
    />
  );
}

export { ExtensionTrustDialog };
export type { ExtensionTrustDialogProps };
