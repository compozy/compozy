import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import {
  BadgeCheck,
  CircleAlert,
  CircleCheck,
  Hand,
  KeyRound,
  Package,
  ScrollText,
  Shield,
  Stethoscope,
} from "@compozy/ui/icons";

import { Alert, AlertActions, AlertTitle, Button, MonoId } from "@compozy/ui";

import type { MarketplaceCatalogEntryResponse } from "../types";
import {
  MarketplaceExtensionAdvancedCard,
  MarketplaceExtensionManageCard,
} from "./marketplace-detail-extension-rail";
import { MarketplaceExtensionServerSection } from "./marketplace-detail-extension-server";
import {
  ExtensionDiagnostics,
  ExtensionEnvironmentState,
} from "./marketplace-detail-extension-sections";
import { MarketplaceExtensionAboutCard } from "./marketplace-detail-extension";
import {
  MarketplaceDetailColumns,
  MarketplaceDetailSection,
  MarketplaceDetailSectionSkeleton,
} from "./marketplace-detail-shell";
import { MarketplaceDetailWarnings } from "./marketplace-detail-warnings";
import { MarketplaceTrustWarningList } from "./marketplace-trust-warning-list";
import { MarketplaceDetailManageFallbackCard } from "./marketplace-detail-manage-state";
import { ExtensionSetupDialog } from "./extension-setup-dialog";
import { MarketplaceExtensionDependencyNotice } from "./marketplace-extension-dependency-notice";
import {
  type ExtensionEntry,
  ExtensionDeclaredProfiles,
  ExtensionKitInventoryPanel,
  ExtensionKitInventoryPlaceholder,
  type ExtensionLogEventSource,
  ExtensionLogPanel,
  ExtensionProvenanceDialog,
  ExtensionSkippedComponents,
  extensionTrustFacts,
  RemoveExtensionDialog,
  selectExtensionSkippedDiagnostics,
  useExtensionDetailState,
} from "@/systems/extensions";

interface MarketplaceDetailExtensionInstalledProps {
  data: MarketplaceCatalogEntryResponse;
  logEventSourceFactory?: (url: string) => ExtensionLogEventSource;
  /** Server cards poll their live Settings definition only while this is on. */
  liveDataEnabled?: boolean;
}

/**
 * Installed extension detail, calm by default: what's inside and anything that needs the user
 * (setup, problems) stay open; activity, access, and profile placement sit closed below. The rail
 * manages it — Manage, a Server card per provided MCP server, About — and keeps the operator
 * facts (process, provenance, remote access) in one closed Advanced card.
 */
function MarketplaceDetailExtensionInstalled({
  data,
  logEventSourceFactory,
  liveDataEnabled = true,
}: MarketplaceDetailExtensionInstalledProps) {
  const locale = useLocale();

  const entry = data.entry;
  const name = entry.installed_name?.trim() || entry.name;
  const state = useExtensionDetailState(name, {
    logEventSourceFactory,
    updateVersion: entry.version,
  });
  const detailData = state.detail.data;

  if (!detailData) {
    return (
      <MarketplaceDetailColumns
        main={
          <>
            <MarketplaceDetailWarnings warnings={entry.trust?.warnings} />
            {state.detail.isLoading ? <MarketplaceInstalledSectionsPlaceholder /> : null}
          </>
        }
        rail={
          <>
            <MarketplaceDetailManageFallbackCard
              error={state.detail.error ?? null}
              isLoading={state.detail.isLoading}
              label={m.marketplace_extension({}, { locale })}
              onRetry={() => void state.detail.refetch()}
              testId={
                state.detail.isLoading
                  ? "marketplace-extension-manage-loading"
                  : "marketplace-extension-manage-error"
              }
            />
            <MarketplaceExtensionServerSection
              inputs={data.extension?.inputs ?? []}
              servers={data.extension?.mcp_servers ?? []}
            />
            <MarketplaceExtensionAboutCard data={data} />
          </>
        }
      />
    );
  }

  const { extension } = detailData;
  const facts = extensionTrustFacts(extension);

  return (
    <>
      <MarketplaceDetailColumns
        main={
          <>
            <MarketplaceExtensionKitSection state={state} />
            <MarketplaceExtensionEnvironmentSection extension={extension} />
            <MarketplaceExtensionProblemsSection
              extension={extension}
              warnings={entry.trust?.warnings ?? []}
            />
            <MarketplaceDetailSection
              defaultOpen={false}
              icon={ScrollText}
              title={m.marketplace_activity({}, { locale })}
            >
              <ExtensionLogPanel bare logs={state.logs} name={name} />
            </MarketplaceDetailSection>
            <MarketplaceExtensionAccessSection extension={extension} />
            <MarketplaceExtensionProfilesSection extension={extension} />
          </>
        }
        rail={
          <>
            <MarketplaceExtensionSetupNotice
              missing={extension.missing_inputs.length}
              onRequestSetup={state.requestSetup}
            />
            <MarketplaceExtensionDependencyNotice
              dependencies={extension.unmet_dependencies ?? []}
            />
            <MarketplaceExtensionManageCard
              extension={extension}
              facts={facts}
              onRequestProvenance={state.requestProvenance}
              onRequestRemoval={state.requestRemoval}
              onRequestSetup={state.requestSetup}
              onToggleEnabled={state.requestToggle}
              togglePending={state.toggle.isPending}
            />
            <MarketplaceExtensionServerSection
              inputs={data.extension?.inputs ?? extension.inputs}
              installed
              liveDataEnabled={liveDataEnabled}
              missingInputs={extension.missing_inputs}
              servers={extension.mcp_servers}
            />
            <MarketplaceExtensionAboutCard data={data} />
            <MarketplaceExtensionAdvancedCard data={data} extension={extension} facts={facts} />
          </>
        }
      />
      {state.activeDialog === "setup" ? (
        <ExtensionSetupDialog extension={extension} onClose={state.dismissDialog} />
      ) : null}
      <ExtensionProvenanceDialog
        extension={extension}
        onOpenChange={open => (open ? state.requestProvenance() : state.dismissDialog())}
        open={state.activeDialog === "provenance"}
      />
      <RemoveExtensionDialog
        canRemovePermanently
        displayName={entry.name}
        extension={extension}
        onOpenChange={open => (open ? state.requestRemoval() : state.dismissDialog())}
        onRemoved={() => void state.navigate({ search: {}, to: "/marketplace/installed" })}
        open={state.activeDialog === "remove"}
      />
    </>
  );
}

/**
 * The sections every installed entry has, while its record loads, so the rail does not drop under
 * them in one column. The Manage card owns the loading announcement.
 */
function MarketplaceInstalledSectionsPlaceholder() {
  const locale = useLocale();

  return (
    <>
      <MarketplaceDetailSectionSkeleton
        icon={Package}
        title={m.marketplace_whats_inside({}, { locale })}
      >
        <ExtensionKitInventoryPlaceholder />
      </MarketplaceDetailSectionSkeleton>
      <MarketplaceDetailSectionSkeleton
        icon={ScrollText}
        title={m.marketplace_activity({}, { locale })}
      />
      <MarketplaceDetailSectionSkeleton
        icon={Shield}
        title={m.marketplace_what_it_can_do({}, { locale })}
      />
    </>
  );
}

type ExtensionDetailState = ReturnType<typeof useExtensionDetailState>;

/** Required inputs the daemon reports unresolved; Set up opens the same dialog as Actions → Setup…. */
function MarketplaceExtensionSetupNotice({
  missing,
  onRequestSetup,
}: {
  missing: number;
  onRequestSetup: () => void;
}) {
  const locale = useLocale();

  if (missing === 0) return null;
  return (
    <Alert data-testid="marketplace-extension-setup-notice" role="status" variant="warning">
      <CircleAlert aria-hidden="true" />
      <AlertTitle>
        {m.marketplace_needs_setup({}, { locale })}{" "}
        {missing === 1
          ? m.marketplace_missing_required_input({ missing }, { locale })
          : m.marketplace_missing_required_inputs({ missing }, { locale })}
      </AlertTitle>
      <AlertActions>
        <Button onClick={onRequestSetup} size="sm" type="button" variant="neutral">
          {m.marketplace_set_up({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}

function MarketplaceExtensionKitSection({ state }: { state: ExtensionDetailState }) {
  const locale = useLocale();

  const items = state.inventory.data?.items;
  const total = items?.length ?? 0;
  const skippedDiagnostics = selectExtensionSkippedDiagnostics(state.inventory.data?.diagnostics);
  const allLive = total > 0 && items!.every(item => item.live);
  const settled = !state.inventory.isLoading && !state.inventory.error;
  const summary = settled
    ? `${total} ${total === 1 ? m.marketplace_item({}, { locale }) : m.marketplace_items({}, { locale })}${allLive ? m.marketplace_all_ready({}, { locale }) : ""}`
    : undefined;
  return (
    <MarketplaceDetailSection
      data-testid="marketplace-extension-kit"
      icon={Package}
      summary={summary}
      title={m.marketplace_whats_inside({}, { locale })}
    >
      <ExtensionKitInventoryPanel
        bare
        error={state.inventory.error}
        isLoading={state.inventory.isLoading}
        items={items}
        onRetry={() => void state.inventory.refetch()}
        showEmptyState={skippedDiagnostics.length === 0}
      />
      {settled ? (
        <ExtensionSkippedComponents diagnostics={skippedDiagnostics} ingestedCount={total} />
      ) : null}
    </MarketplaceDetailSection>
  );
}

function MarketplaceExtensionAccessSection({ extension }: { extension: ExtensionEntry }) {
  const locale = useLocale();

  const capabilities = extension.capabilities ?? [];
  const permissions = extension.permissions ?? [];
  return (
    <MarketplaceDetailSection
      data-testid="marketplace-extension-access"
      defaultOpen={false}
      icon={Shield}
      summary={`${capabilities.length} ${capabilities.length === 1 ? m.marketplace_capability({}, { locale }) : m.marketplace_capabilities({}, { locale })} · ${permissions.length} ${permissions.length === 1 ? m.marketplace_permission({}, { locale }) : m.marketplace_permissions({}, { locale })}`}
      title={m.marketplace_what_it_can_do({}, { locale })}
    >
      <MarketplaceExtensionAccessRow
        description={
          capabilities.length
            ? m.marketplace_features_other_extensions_and_skills_can_build_on({}, { locale })
            : m.marketplace_none_2({}, { locale })
        }
        icon={<BadgeCheck aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />}
        title={m.marketplace_capabilities_it_provides({}, { locale })}
        values={capabilities}
      />
      <MarketplaceExtensionAccessRow
        description={
          permissions.length
            ? m.marketplace_allowed_while_the_extension_is_on_removed_when({}, { locale })
            : m.marketplace_none_it_doesnt_ask_for_any_special_access({}, { locale })
        }
        icon={<Hand aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />}
        title={m.marketplace_permissions_it_needs({}, { locale })}
        values={permissions}
      />
    </MarketplaceDetailSection>
  );
}

function MarketplaceExtensionAccessRow({
  description,
  icon,
  title,
  values,
}: {
  description: string;
  icon: React.ReactNode;
  title: string;
  values: readonly string[];
}) {
  return (
    <div className="flex items-start gap-2.5 border-t border-line-soft px-4 py-3 first:border-t-0">
      {icon}
      <div className="min-w-0">
        <p className="text-body font-medium text-fg">{title}</p>
        <p className="mt-0.5 max-w-prose text-form-label leading-relaxed text-muted-foreground">
          {description}
        </p>
        {values.length ? (
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            {values.map(value => (
              <MonoId key={value} value={value} />
            ))}
          </div>
        ) : null}
      </div>
    </div>
  );
}

function MarketplaceExtensionEnvironmentSection({ extension }: { extension: ExtensionEntry }) {
  const locale = useLocale();

  const required = extension.requires_env ?? [];
  const missing = extension.missing_env ?? [];
  const bound = extension.bound_env_keys ?? [];
  const daemonOnly = extension.daemon_env ?? [];
  if (!required.length && !bound.length) return null;
  const summary = missing.length
    ? m.marketplace_count_missing({ count: missing.length }, { locale })
    : daemonOnly.length
      ? m.marketplace_still_needs_setup({}, { locale })
      : required.length
        ? m.marketplace_all_set({}, { locale })
        : undefined;
  return (
    <MarketplaceDetailSection
      data-testid="marketplace-extension-environment"
      defaultOpen={missing.length > 0 || daemonOnly.length > 0}
      icon={KeyRound}
      summary={summary}
      title={m.marketplace_setup({}, { locale })}
    >
      <div className="px-4 py-3">
        <ExtensionEnvironmentState
          typed={Boolean(extension.inputs?.length)}
          daemonOnly={daemonOnly}
          bound={bound}
          missing={missing}
          required={required}
        />
      </div>
    </MarketplaceDetailSection>
  );
}

/** Diagnostics, the last error, and trust warnings in one section — absent when all is well. */
function MarketplaceExtensionProblemsSection({
  extension,
  warnings,
}: {
  extension: ExtensionEntry;
  warnings: NonNullable<NonNullable<MarketplaceCatalogEntryResponse["entry"]["trust"]>["warnings"]>;
}) {
  const locale = useLocale();

  const diagnostics = extension.diagnostics ?? [];
  const count = diagnostics.length + warnings.length + (extension.last_error ? 1 : 0);
  if (count === 0) return null;
  return (
    <MarketplaceDetailSection
      data-testid="marketplace-extension-diagnostics"
      icon={Stethoscope}
      summary={`${count} ${count === 1 ? m.marketplace_problem({}, { locale }) : m.marketplace_problems_2({}, { locale })}`}
      title={m.marketplace_problems({}, { locale })}
    >
      <div className="flex flex-col gap-2 p-3">
        <ExtensionDiagnostics diagnostics={diagnostics} lastError={extension.last_error} />
        <MarketplaceTrustWarningList items={warnings} />
      </div>
    </MarketplaceDetailSection>
  );
}

function MarketplaceExtensionProfilesSection({ extension }: { extension: ExtensionEntry }) {
  const locale = useLocale();

  const profiles = extension.declared_profiles ?? [];
  const placements = extension.placements ?? [];
  if (profiles.length === 0 && placements.length === 0) return null;
  const needsAttention =
    profiles.some(profile => profile.needs_setup) ||
    placements.some(placement => placement.dormant);
  return (
    <MarketplaceDetailSection
      defaultOpen={needsAttention}
      icon={CircleCheck}
      title={m.marketplace_profiles_and_placement({}, { locale })}
    >
      <ExtensionDeclaredProfiles extension={extension} />
    </MarketplaceDetailSection>
  );
}

export { MarketplaceDetailExtensionInstalled };
export type { MarketplaceDetailExtensionInstalledProps };
