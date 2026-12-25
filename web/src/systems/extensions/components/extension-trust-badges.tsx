import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extensions";
import { useLocale } from "@compozy/i18n/react";
import { Pill, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { extensionSourceKindLabel } from "../lib/extension-source-kind";
import type { ExtensionTrustFacts } from "../lib/extension-trust-facts";
import {
  EXTENSION_AGENT_PLUGIN_FORMAT,
  EXTENSION_AGENT_PLUGIN_LABEL,
  EXTENSION_CHECKSUM_VERIFIED_LABEL,
  EXTENSION_DEV_LABEL,
  EXTENSION_DIGEST_MATCHED_LABEL,
  EXTENSION_OVERRIDES_PUBLISHED_LABEL,
} from "./extension-trust-badge-constants";

const digestMatchedHintForLocale = (locale = getLocale()) =>
  m.extensions_integrity_only_the_downloaded_archive_matches_its_published({}, { locale });
const checksumVerifiedHintForLocale = (locale = getLocale()) =>
  m.extensions_the_catalog_pins_this_archives_checksum_for_a({}, { locale });

function BadgeWithHint({
  hint,
  label,
  testId,
  tone,
}: {
  hint: string;
  label: string;
  testId: string;
  tone: "info" | "success";
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Pill data-testid={testId} mono size="xs" tone={tone}>
            {label}
          </Pill>
        }
      />
      <TooltipContent>{hint}</TooltipContent>
    </Tooltip>
  );
}

/**
 * The format identity, kept distinct from the trust badges above: it says which manifest format the
 * daemon ingested, never whether the package is trusted. Native extensions render nothing — the
 * badge marks the exception, not the rule.
 */
export function ExtensionFormatBadge({ format }: { format?: string | null }) {
  const locale = useLocale();

  if (format?.trim() !== EXTENSION_AGENT_PLUGIN_FORMAT) return null;
  return (
    <Pill data-testid="extension-format-badge" mono size="xs">
      {EXTENSION_AGENT_PLUGIN_LABEL(locale)}
    </Pill>
  );
}

/**
 * Four distinct labels, never merged: a dev overlay, the published row it shadows, archive
 * integrity, and curated checksum pinning. Only curated checksum pinning reads as verified.
 */
export function ExtensionTrustBadges({
  facts,
  showRegistryTier = true,
  showSource = false,
}: {
  facts: ExtensionTrustFacts;
  /** Disable where a dedicated registry-tier row already carries the value. */
  showRegistryTier?: boolean;
  showSource?: boolean;
}) {
  const locale = useLocale();

  return (
    <>
      {facts.dev ? (
        <Pill data-testid="extension-dev-badge" mono size="xs" tone="neutral">
          {EXTENSION_DEV_LABEL}
        </Pill>
      ) : null}
      {facts.overridesPublished ? (
        <Pill data-testid="extension-overrides-published-badge" mono size="xs" tone="warning">
          {EXTENSION_OVERRIDES_PUBLISHED_LABEL(locale)}
        </Pill>
      ) : null}
      {/* A dev overlay already says `dev`; repeating it as the source adds no information. */}
      {showSource && !(facts.dev && facts.source === EXTENSION_DEV_LABEL) ? (
        <Pill data-testid="extension-source-badge" mono size="xs">
          {extensionSourceKindLabel(facts.source, locale)}
        </Pill>
      ) : null}
      {showRegistryTier && facts.registryTier ? (
        <Pill data-testid="extension-registry-tier-badge" mono size="xs">
          {facts.registryTier}
        </Pill>
      ) : null}
      {facts.digestMatched ? (
        <BadgeWithHint
          hint={digestMatchedHintForLocale(locale)}
          label={EXTENSION_DIGEST_MATCHED_LABEL(locale)}
          testId="extension-digest-matched-badge"
          tone="info"
        />
      ) : null}
      {facts.checksumVerified ? (
        <BadgeWithHint
          hint={checksumVerifiedHintForLocale(locale)}
          label={EXTENSION_CHECKSUM_VERIFIED_LABEL(locale)}
          testId="extension-checksum-verified-badge"
          tone="success"
        />
      ) : null}
    </>
  );
}
