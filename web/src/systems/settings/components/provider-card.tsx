import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";

import {
  Button,
  CatalogCard,
  CatalogCardSkeleton,
  cn,
  Pill,
  Skeleton,
  SkeletonText,
} from "@compozy/ui";

import { providerListingView } from "../lib/provider-listing-view";
import { providerLogoKey } from "../lib/provider-logo-key";
import type { ProviderProxyRouteView } from "../lib/provider-proxy-view";
import type { SettingsProviderEntry } from "../types";
import { ProviderEnabledSwitch } from "./provider-enabled-switch";
import { ProviderLogo } from "./provider-logo";
import { ProviderStatusLabel } from "./provider-status-label";

const PROVIDER_GRID_CLASS =
  "grid w-full min-w-0 grid-cols-[repeat(auto-fill,minmax(min(100%,--spacing(68)),1fr))] content-start gap-3";
const PROVIDER_CARD_BODY_CLASS =
  "flex w-full min-w-0 flex-1 flex-col gap-2.5 rounded-lg px-4 py-3.5 text-start focus-visible:outline-none focus-visible:shadow-focus-inset";
const PROVIDER_CARD_FOOTER_CLASS =
  "mt-auto flex w-full items-end justify-between gap-2 border-t border-line-soft pt-2.5 text-form-label text-muted-foreground";

/** The grid every provider card sits in, shared by the loaded list and its loading shape. */
export function ProviderCardGrid({ className, ...props }: ComponentProps<"section">) {
  return <section className={cn(PROVIDER_GRID_CLASS, className)} {...props} />;
}

interface ProviderCardProps {
  provider: SettingsProviderEntry;
  onOpen: (entry: SettingsProviderEntry) => void;
  /** The route of a provider that uses the provider proxy. It replaces the sign-in. */
  proxyRoute?: ProviderProxyRouteView | null;
  onOpenProxy?: () => void;
}

/** Provider tile: identity, readiness, and how it signs in. */
export function ProviderCard({ provider, onOpen, proxyRoute, onOpenProxy }: ProviderCardProps) {
  const locale = useLocale();

  const view = providerListingView(provider, locale, proxyRoute);
  const testId = `settings-page-providers-card-${provider.name}`;
  const disabled = view.state.label === "disabled";

  return (
    <CatalogCard actionable className="relative gap-0 p-0" data-state={view.state.label}>
      <button
        className={cn("group", PROVIDER_CARD_BODY_CLASS, disabled && "opacity-60")}
        data-testid={testId}
        onClick={() => onOpen(provider)}
        type="button"
      >
        {/* Room for the switch, which sits outside this button so it never opens the detail. */}
        <span
          className={cn(
            "flex w-full min-w-0 items-center gap-2.5",
            provider.default ? "pe-20" : "pe-10"
          )}
        >
          <CatalogCard.Logo data-testid={`${testId}-logo`} size="lg">
            <ProviderLogo className="size-4.5" provider={providerLogoKey(provider)} />
          </CatalogCard.Logo>
          <CatalogCard.Title data-testid={`${testId}-name`} title={view.displayName}>
            {view.displayName}
          </CatalogCard.Title>
        </span>
        <span className="flex flex-wrap items-center gap-2">
          {provider.default ? (
            <Pill data-testid={`${testId}-default`} tone="neutral">
              {m.settings_providers_default({}, { locale })}
            </Pill>
          ) : null}
          <ProviderStatusLabel
            data-state={view.state.label}
            data-testid={`${testId}-status`}
            label={view.status.label}
            tone={view.status.tone}
          />
        </span>
        <span className={PROVIDER_CARD_FOOTER_CLASS}>
          <span className="min-w-0 flex-1 wrap-anywhere">{view.authSummary}</span>
          <span
            className={cn(
              "shrink-0 text-form-label font-medium text-fg-2 transition-colors duration-fast motion-reduce:transition-none",
              "group-hover:text-fg-strong group-focus-visible:text-fg-strong"
            )}
          >
            {view.actionLabel}
          </span>
        </span>
      </button>
      {proxyRoute && onOpenProxy ? (
        <span className="px-4 pb-3">
          <Button
            className="px-0"
            data-testid={`${testId}-proxy`}
            onClick={onOpenProxy}
            size="sm"
            type="button"
            variant="link"
          >
            {m.settings_providers_proxy_settings({}, { locale })}
          </Button>
        </span>
      ) : null}
      <ProviderEnabledSwitch className="absolute top-3.5 end-4 min-h-10" provider={provider} />
    </CatalogCard>
  );
}

/**
 * `count` provider cards in skeleton form: the real card surface with the identity row, readiness
 * line and sign-in footer as placeholders. Siblings, so put them in a `ProviderCardGrid`.
 */
export function ProviderCardSkeleton({ count = 6 }: { count?: number }) {
  return (
    <CatalogCardSkeleton className="p-0" count={count}>
      <div className={PROVIDER_CARD_BODY_CLASS}>
        <span className="flex w-full min-w-0 items-center gap-2.5">
          <CatalogCard.Logo size="lg">
            <Skeleton className="size-full rounded-sm" />
          </CatalogCard.Logo>
          <CatalogCard.Title>
            <SkeletonText className="w-28" />
          </CatalogCard.Title>
          <Skeleton className="ms-auto h-switch-sm w-switch-sm rounded-pill" />
        </span>
        <Skeleton className="h-4 w-28 rounded-pill" />
        <span className={PROVIDER_CARD_FOOTER_CLASS}>
          <SkeletonText className="w-32" />
          <SkeletonText className="w-10" />
        </span>
      </div>
    </CatalogCardSkeleton>
  );
}
