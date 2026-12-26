import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { SlidersHorizontal, Wrench } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Eyebrow, MonoId, Pill, PropertyRow } from "@compozy/ui";

import { formatUptimeSeconds } from "@/lib/format-time";

import type { MarketplaceCatalogEntryResponse } from "../types";
import { MarketplaceDetailExtensionActions } from "./marketplace-detail-extension-actions";
import { MarketplaceDetailRailCard } from "./marketplace-detail-shell";
import {
  type ExtensionEntry,
  ExtensionFormatBadge,
  ExtensionTrustBadges,
  extensionTrustFacts,
  VerifiedMark,
} from "@/systems/extensions";

const DEFAULT_PROFILE_ID = "default";

interface MarketplaceExtensionManageCardProps {
  extension: ExtensionEntry;
  facts: ReturnType<typeof extensionTrustFacts>;
  onRequestProvenance: () => void;
  onRequestRemoval: () => void;
  onRequestSetup: () => void;
  onToggleEnabled: (enabled: boolean) => void;
  togglePending: boolean;
}

function MarketplaceExtensionManageCard({
  extension,
  facts,
  onRequestProvenance,
  onRequestRemoval,
  onRequestSetup,
  onToggleEnabled,
  togglePending,
}: MarketplaceExtensionManageCardProps) {
  const locale = useLocale();

  const status = extensionStatusWord(extension, locale);
  return (
    <MarketplaceDetailRailCard
      icon={SlidersHorizontal}
      summary={<span data-testid="marketplace-extension-status-word">{status}</span>}
      title={m.marketplace_manage({}, { locale })}
    >
      <MarketplaceDetailExtensionActions
        extension={extension}
        facts={facts}
        onRequestProvenance={onRequestProvenance}
        onRequestRemoval={onRequestRemoval}
        onRequestSetup={onRequestSetup}
        onToggleEnabled={onToggleEnabled}
        togglePending={togglePending}
      />
      <div className="px-3.5">
        {!extension.enabled &&
        extension.failure_code === "restart_limit_reached" &&
        extension.last_error ? (
          <p className="pb-1 text-eyebrow leading-relaxed wrap-anywhere text-muted-foreground">
            {extension.last_error}
          </p>
        ) : null}
        <PropertyRow label={m.marketplace_installed_in({}, { locale })}>
          {extensionPlacementWord(extension, locale)}
        </PropertyRow>
      </div>
    </MarketplaceDetailRailCard>
  );
}

/** Summarize the current runtime state and distinguish a supervisor stop from a manual disable. */
function extensionStatusWord(extension: ExtensionEntry, locale = getLocale()): string {
  if (
    !extension.enabled &&
    extension.failure_code === "restart_limit_reached" &&
    extension.consecutive_failures > 0
  ) {
    if (extension.consecutive_failures === 1)
      return m.marketplace_disabled_after_one_failure({}, { locale });
    return m.marketplace_disabled_after_failures(
      { count: extension.consecutive_failures },
      { locale }
    );
  }
  if (!extension.enabled) return m.marketplace_off({}, { locale });
  const troubled =
    extension.consecutive_failures > 0 ||
    Boolean(extension.failure_code) ||
    (Boolean(extension.health) && extension.health !== "healthy");
  if (troubled)
    return extension.restart_backoff_ms > 0
      ? m.marketplace_having_trouble_restarting({}, { locale })
      : m.marketplace_having_trouble({}, { locale });
  return extension.daemon_running
    ? m.marketplace_running({}, { locale })
    : m.marketplace_on({}, { locale });
}

function extensionPlacementWord(extension: ExtensionEntry, locale = getLocale()): string {
  const profile = extension.profile || DEFAULT_PROFILE_ID;
  const where = extension.workspace_id
    ? m.marketplace_this_project({}, { locale })
    : m.marketplace_all_projects({}, { locale });
  return profile === DEFAULT_PROFILE_ID
    ? where
    : m.marketplace_where_profile_profile({ where, profile }, { locale });
}

/**
 * Advanced: the operator facts — process status, where the package came from, and the remote
 * access consent — kept one step deeper and closed unless remote access needs confirmation.
 */
function MarketplaceExtensionAdvancedCard({
  data,
  extension,
  facts,
}: {
  data: MarketplaceCatalogEntryResponse;
  extension: ExtensionEntry;
  facts: ReturnType<typeof extensionTrustFacts>;
}) {
  const locale = useLocale();

  return (
    <MarketplaceDetailRailCard
      data-testid="marketplace-extension-advanced"
      defaultOpen={false}
      icon={Wrench}
      title={m.marketplace_advanced({}, { locale })}
    >
      <MarketplaceExtensionRuntimeRows extension={extension} facts={facts} />
      <MarketplaceExtensionProvenanceRows extension={extension} facts={facts} />
      <MarketplaceRailGroup title={m.marketplace_package({}, { locale })}>
        <PropertyRow label={m.marketplace_entry_id({}, { locale })} mono>
          {data.entry.entry_id}
        </PropertyRow>
        {extension.workspace_id ? (
          <PropertyRow label={m.marketplace_project_id({}, { locale })} mono>
            {extension.workspace_id}
          </PropertyRow>
        ) : null}
        <PropertyRow label={m.marketplace_profile({}, { locale })} mono>
          {extension.profile || DEFAULT_PROFILE_ID}
        </PropertyRow>
      </MarketplaceRailGroup>
    </MarketplaceDetailRailCard>
  );
}

function MarketplaceRailGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section
      aria-label={title}
      className="border-t border-line-soft px-3.5 pt-2 pb-1 first:border-t-0"
    >
      <Eyebrow className="text-faint">{title}</Eyebrow>
      {children}
    </section>
  );
}

function MarketplaceExtensionRuntimeRows({
  extension,
  facts,
}: {
  extension: ExtensionEntry;
  facts: ReturnType<typeof extensionTrustFacts>;
}) {
  const locale = useLocale();

  return (
    <MarketplaceRailGroup title={m.marketplace_status({}, { locale })}>
      <div data-testid="marketplace-extension-runtime">
        <PropertyRow
          editor={
            <Pill form="plain" mono tone={extension.daemon_running ? "success" : "neutral"}>
              <Pill.Dot />
              {extension.state}
            </Pill>
          }
          label={m.marketplace_state({}, { locale })}
        />
        {extension.health ? (
          <PropertyRow
            editor={
              <Pill form="plain" mono tone={extension.health === "healthy" ? "success" : "warning"}>
                <Pill.Dot />
                {extension.health}
              </Pill>
            }
            label={m.marketplace_health({}, { locale })}
          />
        ) : null}
        {extension.health_message ? (
          <p className="pb-1 text-eyebrow leading-relaxed wrap-anywhere text-muted-foreground">
            {extension.health_message}
          </p>
        ) : null}
        <PropertyRow label={m.marketplace_process_id({}, { locale })} mono>
          {extension.pid ? String(extension.pid) : "—"}
        </PropertyRow>
        <PropertyRow label={m.marketplace_uptime({}, { locale })} mono>
          {formatUptimeSeconds(extension.uptime_seconds, locale)}
        </PropertyRow>
        <PropertyRow label={m.marketplace_failures({}, { locale })} mono>
          <span
            className={extension.consecutive_failures > 0 ? "text-destructive" : undefined}
            data-testid="extension-consecutive-failures"
          >
            {String(extension.consecutive_failures)}
          </span>
        </PropertyRow>
        <PropertyRow
          label={m.marketplace_backoff({}, { locale })}
          mono
          valueTitle={m.marketplace_restart_backoff({}, { locale })}
        >
          <span data-testid="extension-restart-backoff">
            {extension.restart_backoff_ms > 0
              ? `${extension.restart_backoff_ms} ms`
              : m.marketplace_no_restart_backoff({}, { locale })}
          </span>
        </PropertyRow>
        {extension.failure_code ? (
          <PropertyRow
            editor={
              <Pill data-testid="extension-failure-code" mono tone="destructive">
                {extension.failure_code}
              </Pill>
            }
            label={m.marketplace_failure_code({}, { locale })}
          />
        ) : null}
        {facts.originPath ? (
          <PropertyRow
            label={m.marketplace_origin({}, { locale })}
            mono
            valueTitle={facts.originPath}
          >
            <span data-testid="extension-origin-path">{facts.originPath}</span>
          </PropertyRow>
        ) : null}
        {extension.generation_hash ? (
          <PropertyRow
            editor={<MonoId value={extension.generation_hash} />}
            label={m.marketplace_generation({}, { locale })}
          />
        ) : null}
      </div>
    </MarketplaceRailGroup>
  );
}

function MarketplaceExtensionProvenanceRows({
  extension,
  facts,
}: {
  extension: ExtensionEntry;
  facts: ReturnType<typeof extensionTrustFacts>;
}) {
  const locale = useLocale();

  const provenance = extension.provenance;
  return (
    <MarketplaceRailGroup title={m.marketplace_provenance({}, { locale })}>
      <div
        className="flex flex-wrap items-center gap-1.5 py-1.5"
        data-testid="extension-trust-badges"
      >
        <ExtensionFormatBadge format={extension.format} />
        <ExtensionTrustBadges facts={facts} showRegistryTier={false} showSource />
      </div>
      <PropertyRow label={m.marketplace_installed_from({}, { locale })} mono>
        {provenance?.installed_from ?? extension.source}
      </PropertyRow>
      <PropertyRow
        label={m.marketplace_source({}, { locale })}
        mono
        valueTitle={provenance?.source_url ?? provenance?.slug ?? extension.source}
      >
        {provenance?.source_url ?? provenance?.slug ?? extension.source}
      </PropertyRow>
      <PropertyRow
        editor={
          provenance?.checksum_sha256 ? <MonoId value={provenance.checksum_sha256} /> : undefined
        }
        label={m.marketplace_checksum({}, { locale })}
      >
        {provenance?.checksum_sha256 ? undefined : "—"}
      </PropertyRow>
      <PropertyRow
        editor={
          <Pill
            data-testid="extension-provenance-digest"
            mono
            size="xs"
            tone={facts.digestMatched ? "info" : "neutral"}
          >
            {facts.digestMatched
              ? m.marketplace_digest_matched({}, { locale })
              : m.marketplace_no_digest_recorded({}, { locale })}
          </Pill>
        }
        label={m.marketplace_archive({}, { locale })}
      />
      <PropertyRow
        editor={
          <span className="inline-flex items-center gap-1.5">
            <Pill
              data-testid="extension-provenance-checksum"
              mono
              size="xs"
              tone={facts.checksumVerified ? "success" : "neutral"}
            >
              {facts.checksumVerified
                ? m.marketplace_verified({}, { locale })
                : m.marketplace_not_pinned({}, { locale })}
            </Pill>
            <VerifiedMark verified={facts.checksumVerified} />
          </span>
        }
        label={m.marketplace_curated_checksum({}, { locale })}
      />
      <PropertyRow label={m.marketplace_registry_tier({}, { locale })} mono>
        {facts.registryTier ?? "—"}
      </PropertyRow>
    </MarketplaceRailGroup>
  );
}

export { MarketplaceExtensionAdvancedCard, MarketplaceExtensionManageCard };
export type { MarketplaceExtensionManageCardProps };
