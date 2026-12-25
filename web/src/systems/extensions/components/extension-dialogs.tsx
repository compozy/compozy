import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extensions";
import { useLocale } from "@compozy/i18n/react";
import { BadgeCheck, PackageX } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  ConfirmDialog,
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Eyebrow,
  MonoId,
  RadioCardGroup,
  SkeletonRegion,
  SkeletonText,
  type RadioCardGroupOption,
} from "@compozy/ui";

import { useExtensionProvenance } from "../hooks/use-extensions";
import { useRemoveExtension } from "../hooks/use-extension-actions";
import { extensionInstallationScope } from "../lib/extension-installation-scope";
import { extensionSourceKindLabel } from "../lib/extension-source-kind";
import { extensionTrustFacts } from "../lib/extension-trust-facts";
import type { ExtensionEntry, ExtensionProvenance } from "../types";
import { ExtensionTrustBadges } from "./extension-trust-badges";

export function ExtensionProvenanceDialog({
  extension,
  open,
  onOpenChange,
}: {
  extension: ExtensionEntry | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const locale = useLocale();

  const query = useExtensionProvenance(extension?.name ?? "", open);
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg" unframed>
        <DialogHeader variant="ruled">
          <Eyebrow>{m.extensions_provenance_2({}, { locale })}</Eyebrow>
          <DialogTitle>
            {m.extensions_provenance({}, { locale })} {extension?.name}
          </DialogTitle>
          <DialogDescription>
            {m.extensions_where_this_extension_came_from_and_how_it({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        <div className="px-5 py-4" data-testid="extension-provenance-content">
          {query.isLoading ? (
            <ProvenanceSkeleton />
          ) : query.error ? (
            <p className="text-small-body text-destructive">{query.error.message}</p>
          ) : query.data ? (
            <ProvenanceFields provenance={query.data} />
          ) : (
            <p className="text-small-body text-muted-foreground">
              {m.extensions_no_provenance_data_is_available({}, { locale })}
            </p>
          )}
        </div>
        <DialogFooter variant="ruled">
          <DialogClose render={<Button type="button" variant="ghost" />}>
            {m.extensions_done({}, { locale })}
          </DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

const provenanceTermForLocale = (locale = getLocale()) =>
  ({
    sourceKind: m.extensions_source_kind({}, { locale }),
    source: m.extensions_source({}, { locale }),
    checksum: m.extensions_checksum({}, { locale }),
    archiveDigest: m.extensions_archive_digest({}, { locale }),
    trust: m.extensions_integrity_and_trust({}, { locale }),
    registryTier: m.extensions_registry_tier({}, { locale }),
    installedBy: m.extensions_installed_by({}, { locale }),
  }) as const;

/** The provenance list while it loads: the real terms and row rhythm over placeholder values. */
function ProvenanceSkeleton() {
  const locale = useLocale();

  return (
    <SkeletonRegion label={m.extensions_loading_provenance({}, { locale })}>
      <dl className="divide-y divide-line-soft">
        {Object.values(provenanceTermForLocale(locale)).map(term => (
          <ProvenanceRow key={term} term={term}>
            <span className="text-small-body">
              <SkeletonText className="w-56" />
            </span>
          </ProvenanceRow>
        ))}
      </dl>
    </SkeletonRegion>
  );
}

function ProvenanceFields({ provenance }: { provenance: ExtensionProvenance }) {
  const locale = useLocale();
  const terms = provenanceTermForLocale(locale);
  return (
    <dl className="divide-y divide-line-soft" data-testid="extension-provenance-fields">
      <ProvenanceRow term={terms.sourceKind}>
        <span className="text-small-body text-fg" data-testid="extension-provenance-source-kind">
          {extensionSourceKindLabel(provenance.installed_from, locale)}
        </span>
        <code className="break-all font-mono text-mono-id text-muted-foreground">
          {provenance.installed_from || "—"}
        </code>
      </ProvenanceRow>
      <ProvenanceRow term={terms.source}>
        <code className="break-all font-mono text-eyebrow text-fg">
          {provenance.source_url ?? provenance.slug ?? "—"}
        </code>
      </ProvenanceRow>
      <ProvenanceRow term={terms.checksum}>
        {provenance.checksum_sha256 ? (
          <MonoId value={provenance.checksum_sha256} />
        ) : (
          <code className="font-mono text-eyebrow text-fg">—</code>
        )}
      </ProvenanceRow>
      <ProvenanceRow term={terms.archiveDigest}>
        {provenance.archive_digest_sha256 ? (
          <MonoId value={provenance.archive_digest_sha256} />
        ) : (
          <code className="font-mono text-eyebrow text-fg">—</code>
        )}
      </ProvenanceRow>
      <ProvenanceRow term={terms.trust}>
        <ExtensionTrustBadges facts={extensionTrustFacts(provenance)} showRegistryTier={false} />
        {!provenance.digest_matched && !provenance.checksum_verified ? (
          <span className="text-eyebrow text-muted-foreground">
            {m.extensions_no_integrity_evidence_was_recorded({}, { locale })}
          </span>
        ) : null}
      </ProvenanceRow>
      <ProvenanceRow term={terms.registryTier}>
        <code className="font-mono text-eyebrow text-fg">{provenance.registry_tier || "—"}</code>
      </ProvenanceRow>
      <ProvenanceRow term={terms.installedBy}>
        <code className="font-mono text-eyebrow text-fg">{provenance.installed_by || "—"}</code>
      </ProvenanceRow>
    </dl>
  );
}

function ProvenanceRow({ term, children }: { term: string; children: ReactNode }) {
  return (
    <div className="grid gap-1 py-3 first:pt-0 last:pb-0">
      <dt className="eyebrow text-muted-foreground">{term}</dt>
      <dd className="flex min-w-0 flex-wrap items-center gap-1.5">{children}</dd>
    </div>
  );
}

type RemovalChoice = "remove" | "permanent";

const permanentRemovalConsequenceForLocale = (locale = getLocale()) =>
  m.extensions_the_built_in_will_not_return_on_restart({}, { locale });

const removalChoiceOptionsForLocale = (
  locale = getLocale()
): ReadonlyArray<RadioCardGroupOption<RemovalChoice>> => [
  {
    value: "remove",
    title: m.extensions_remove({}, { locale }),
    description: m.extensions_the_built_in_returns_at_the_next_restart({}, { locale }),
    "data-testid": "remove-extension-choice-remove",
  },
  {
    value: "permanent",
    title: m.extensions_remove_permanently({}, { locale }),
    description: permanentRemovalConsequenceForLocale(locale),
    "data-testid": "remove-extension-choice-permanent",
  },
];

/**
 * Only the global bundled row can be removed for good. The daemon refuses permanent removal of a
 * marketplace or local row, of a dev overlay, and of any workspace-scoped instance.
 */
function canRemoveBuiltinPermanently(extension: ExtensionEntry | null): boolean {
  return extension?.source === "bundled" && extension.dev !== true && !extension.workspace_id;
}

/**
 * `canRemovePermanently` is the viewer's write-permission signal. The web has no per-actor
 * authority field today, so callers pass it for the operator surface; the daemon enforces the
 * same operator check on every permanent request regardless of what the UI shows.
 */
export function RemoveExtensionDialog({
  extension,
  open,
  onOpenChange,
  onRemoved,
  canRemovePermanently = false,
  displayName,
}: {
  extension: ExtensionEntry | null;
  /** The name that the calling page shows. The user still types the technical name to confirm. */
  displayName?: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onRemoved?: () => void;
  canRemovePermanently?: boolean;
}) {
  const locale = useLocale();

  const remove = useRemoveExtension();
  const [removal, setRemoval] = useState<RemovalChoice>("remove");
  // A dev overlay is a workspace link over the published row: unlinking it never deletes the
  // published installation.
  const isDevOverlay = extension?.dev === true;
  const offersPermanent = canRemovePermanently && canRemoveBuiltinPermanently(extension);
  const permanent = offersPermanent && removal === "permanent";
  const title = displayName ?? extension?.name;
  const subject = title ?? m.extensions_this_extension({}, { locale });
  // The choice is per open: a reopened dialog starts from the non-permanent default.
  const closeDialog = (nextOpen: boolean) => {
    if (!nextOpen) setRemoval("remove");
    onOpenChange(nextOpen);
  };
  return (
    <ConfirmDialog
      body={
        offersPermanent ? (
          <RadioCardGroup
            aria-label={m.extensions_removal_type({}, { locale })}
            onValueChange={setRemoval}
            options={removalChoiceOptionsForLocale(locale)}
            value={removal}
          />
        ) : undefined
      }
      cancelLabel={m.extensions_cancel({}, { locale })}
      confirmButtonProps={
        !extension
          ? { disabled: true, "data-testid": "remove-extension-confirm" }
          : { "data-testid": "remove-extension-confirm" }
      }
      confirmLabel={
        isDevOverlay
          ? m.extensions_unlink_local_copy({}, { locale })
          : permanent
            ? m.extensions_remove_permanently({}, { locale })
            : m.extensions_remove_extension({}, { locale })
      }
      confirmTyping={extension?.name}
      description={
        isDevOverlay
          ? m.extensions_unlinks_the_local_development_copy_of_subject_in({ subject }, { locale })
          : m.extensions_removes_subject_and_everything_it_added({ subject }, { locale })
      }
      error={remove.error?.message}
      isPending={remove.isPending}
      note={<RemoveExtensionNote extension={extension} isDevOverlay={isDevOverlay} />}
      noteTone="neutral"
      onConfirm={async () => {
        if (!extension) return;
        // Permanent removal is global: the daemon refuses a workspace or profile with it, so the
        // installation scope is left out of that request.
        await remove.mutateAsync({
          ...(permanent ? {} : extensionInstallationScope(extension)),
          dev: isDevOverlay,
          name: extension.name,
          ...(permanent ? { permanent: true } : {}),
        });
        closeDialog(false);
        onRemoved?.();
      }}
      onOpenChange={closeDialog}
      open={open}
      title={`${isDevOverlay ? m.extensions_unlink({}, { locale }) : m.extensions_remove({}, { locale })} ${title ?? m.extensions_extension({}, { locale })}`}
      tone="destructive"
      confirmIcon={PackageX}
      contentProps={{ "data-testid": "remove-extension-dialog" }}
    />
  );
}

function RemoveExtensionNote({
  extension,
  isDevOverlay,
}: {
  extension: ExtensionEntry | null;
  isDevOverlay: boolean;
}) {
  const locale = useLocale();

  const permissions = extension?.permissions ?? [];
  return (
    <div className="space-y-1">
      {isDevOverlay ? (
        <p>{m.extensions_this_project_goes_back_to_the_published_extension({}, { locale })}</p>
      ) : (
        <RemoveExtensionImpact extension={extension} />
      )}
      <p>
        {m.extensions_permissions_removed({}, { locale })}{" "}
        {permissions.length ? permissions.join(", ") : m.extensions_none({}, { locale })}.
      </p>
    </div>
  );
}

function RemoveExtensionImpact({ extension }: { extension: ExtensionEntry | null }) {
  const locale = useLocale();

  const capabilityCount = extension?.capabilities?.length ?? 0;
  const keepsProfiles =
    (extension?.declared_profiles?.length ?? 0) > 0 ||
    extension?.placements?.some(placement => Boolean(placement.profile?.trim()));
  return (
    <>
      <p>
        {capabilityCount === 1
          ? m.extensions_this_deletes_the_extensions_files_and_removes_the_2(
              { value: capabilityCount.toLocaleString(locale) },
              { locale }
            )
          : m.extensions_this_deletes_the_extensions_files_and_removes_the(
              { value: capabilityCount.toLocaleString(locale) },
              { locale }
            )}
      </p>
      {keepsProfiles ? (
        <p>{m.extensions_declared_profiles_and_their_work_stay({}, { locale })}</p>
      ) : null}
    </>
  );
}

/**
 * One affordance for both enable and update: the daemon refuses either until the operator ratifies
 * the exact digest it returned, so the digest is shown rather than summarised.
 */
export function VerifiedMark({ verified }: { verified: boolean }) {
  const locale = useLocale();

  return verified ? (
    <BadgeCheck
      aria-label={m.extensions_checksum_verified({}, { locale })}
      className="size-3.5 text-success"
    />
  ) : null;
}
