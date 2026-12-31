import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { Button, MetadataList, MetadataListRow, Spinner, Time } from "@compozy/ui";

import { useCheckProviderSignIn } from "../hooks/use-check-provider-sign-in";
import { providerCanDisableRuntimeMCP } from "../lib/mcp-runtime-view-model";
import { providerAuthSummary } from "../lib/provider-copy";
import type { ProviderProxyRouteView } from "../lib/provider-proxy-view";
import { getProviderStateView, providerShowsLogin } from "../lib/provider-state";
import type { SettingsProviderEntry } from "../types";
import { MCPRuntimeModeSwitch } from "./mcp-runtime-mode-switch";
import { ProviderLoginDescriptorView } from "./provider-login-descriptor";
import { ProviderStatusLabel } from "./provider-status-label";

/**
 * The provider's status summary: state, when it was last checked, sign-in and default model, the
 * runtime MCP switch, the sign-in steps, and the one next action. A provider that uses the provider
 * proxy has no sign-in here: its route takes that place, with the link to the proxy settings.
 */
export function ProviderStatusSummary({
  provider,
  onAction,
  proxyRoute,
  onOpenProxy,
}: {
  provider: SettingsProviderEntry;
  /** Runs the next step when it opens the editor (the Configure tab). */
  onAction?: () => void;
  proxyRoute?: ProviderProxyRouteView | null;
  onOpenProxy?: () => void;
}) {
  const locale = useLocale();

  const state = proxyRoute?.state ?? getProviderStateView(provider, locale);
  const checkSignIn = useCheckProviderSignIn();
  const runAction =
    state.cta.intent === "check" ? () => checkSignIn.mutate(provider.name) : onAction;
  const login =
    !proxyRoute && providerShowsLogin(provider, locale) ? provider.auth_status?.login : undefined;
  return (
    <section
      className="flex flex-col gap-3 rounded-lg bg-sunken p-4"
      data-testid="provider-detail-summary"
    >
      <div className="flex flex-col gap-1">
        <ProviderStatusLabel
          data-testid="provider-detail-summary-status"
          label={state.display}
          tone={state.tone}
        />
        <ProviderStatusNotes
          checkedAt={proxyRoute ? undefined : provider.auth_status?.last_probe_at}
          error={checkSignIn.error?.message}
          hint={state.hint}
        />
      </div>
      <ProviderStatusFacts provider={provider} proxyRoute={proxyRoute} />
      <ProviderRuntimeMCPSwitch provider={provider} />
      {login ? (
        <ProviderLoginDescriptorView login={login} testId="inspect-login-descriptor" />
      ) : null}
      {proxyRoute && onOpenProxy ? (
        <Button
          className="w-fit"
          data-testid="provider-detail-summary-proxy"
          onClick={onOpenProxy}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.settings_providers_proxy_settings({}, { locale })}
        </Button>
      ) : null}
      {!proxyRoute && state.label !== "installed" && runAction ? (
        <Button
          className="w-fit"
          data-testid="provider-detail-summary-action"
          disabled={checkSignIn.isPending}
          onClick={runAction}
          size="sm"
          type="button"
          variant="secondary"
        >
          {checkSignIn.isPending ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
          {state.cta.label}
        </Button>
      ) : null}
    </section>
  );
}

function ProviderStatusNotes({
  hint,
  checkedAt,
  error,
}: {
  hint?: string | null;
  checkedAt?: string | null;
  error?: string;
}) {
  const locale = useLocale();

  return (
    <>
      {hint ? <p className="text-small-body text-muted-foreground">{hint}</p> : null}
      {checkedAt ? (
        <p
          className="text-small-body text-muted-foreground"
          data-testid="provider-detail-checked-at"
        >
          {m.settings_providers_checked({}, { locale })}
          <Time iso={checkedAt} mode="relative" />
        </p>
      ) : null}
      {error ? (
        <p className="text-small-body text-destructive" role="alert">
          {error}
        </p>
      ) : null}
    </>
  );
}

function ProviderStatusFacts({
  provider,
  proxyRoute,
}: {
  provider: SettingsProviderEntry;
  proxyRoute?: ProviderProxyRouteView | null;
}) {
  const locale = useLocale();

  const defaultModel = provider.settings.models?.default ?? null;
  return (
    <MetadataList>
      <MetadataListRow label={m.settings_providers_sign_in({}, { locale })}>
        {proxyRoute?.summary ?? providerAuthSummary(provider, locale)}
      </MetadataListRow>
      {defaultModel ? (
        <MetadataListRow label={m.settings_providers_model_default({}, { locale })}>
          <span className="text-fg" data-testid="inspect-default-model">
            {defaultModel}
          </span>
        </MetadataListRow>
      ) : null}
    </MetadataList>
  );
}

function ProviderRuntimeMCPSwitch({ provider }: { provider: SettingsProviderEntry }) {
  const locale = useLocale();

  if (!providerCanDisableRuntimeMCP(provider.name)) return null;
  const displayName = provider.settings.display_name?.trim() || provider.name;
  return (
    <MCPRuntimeModeSwitch
      className="items-start"
      data-testid="provider-detail-runtime-mcp"
      label={m.settings_providers_use_display_name_s_own_mcp_servers_in(
        { display_name: displayName },
        { locale }
      )}
      mode={provider.settings.runtime_mcp ?? "load"}
      provider={provider.name}
      runtimeName={displayName}
    />
  );
}
