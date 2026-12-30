import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Icon,
  Pill,
  Spinner,
  Switch,
  Time,
} from "@compozy/ui";
import {
  useUsageClock,
  type ProviderProxyPatch,
  type ProviderProxyStatus,
} from "@/systems/provider-usage";

import {
  useCheckProviderProxy,
  useUpdateProviderProxy,
} from "../hooks/use-settings-provider-proxy";
import { isProviderProxyCleartext } from "../lib/provider-proxy";
import type { ProviderProxyField } from "../lib/provider-proxy-error";
import {
  providerProxyRows,
  providerProxyStateView,
  type ProviderProxyNotice,
  type ProviderProxyRowView,
  type ProviderProxyStateView,
} from "../lib/provider-proxy-view";
import type { SettingsProviderEntry } from "../types";
import { ProviderProxyCleartextAlert } from "./provider-proxy-cleartext-alert";
import { SettingRow } from "./setting-row";

type SwitchName = "enabled" | "recheck_accounts" | "resume_sessions";

export interface ProviderProxyConnectionProps {
  status: ProviderProxyStatus;
  providers: readonly SettingsProviderEntry[];
  readOnly: boolean;
  onOpenForm: (field: ProviderProxyField) => void;
  onDisconnect: () => void;
}

/** A saved proxy: its state with one step, one row for each provider, the switches and the actions. */
export function ProviderProxyConnection({
  status,
  providers,
  readOnly,
  onOpenForm,
  onDisconnect,
}: ProviderProxyConnectionProps) {
  const locale = useLocale();
  const now = useUsageClock();
  const update = useUpdateProviderProxy();
  const check = useCheckProviderProxy();
  const view = providerProxyStateView(status, locale);
  const busy = update.isPending || check.isPending;

  const switchProps = (name: SwitchName, saved: boolean) => ({
    checked: update.isPending ? (update.variables[name] ?? saved) : saved,
    disabled: readOnly || busy,
    error: update.isError && name in update.variables ? update.error.message : undefined,
    onChange: (next: boolean) => update.mutate({ [name]: next } satisfies ProviderProxyPatch),
  });
  const testsAccounts = status.state !== "connected" || status.recheck.available;
  const recheck = switchProps("recheck_accounts", status.recheck.enabled);

  return (
    <>
      {isProviderProxyCleartext(status) ? (
        <PanelBlock>
          <ProviderProxyCleartextAlert />
        </PanelBlock>
      ) : null}
      <ProxySwitchRow
        {...switchProps("enabled", status.enabled)}
        description={<ProxyStateLine status={status} view={view} />}
        label={m.settings_providers_proxy_enabled({}, { locale })}
        name="enabled"
      />
      {view.notice ? (
        <PanelBlock>
          <ProxyNotice
            checking={check.isPending}
            disabled={busy}
            notice={view.notice}
            onStep={
              readOnly ? undefined : step => (step === "check" ? check.mutate() : onOpenForm(step))
            }
          />
        </PanelBlock>
      ) : null}
      {providerProxyRows(status, providers, now, locale).map(row => (
        <ProxyProviderRow
          disabled={busy}
          error={
            update.isError && row.id in (update.variables.providers ?? {})
              ? update.error.message
              : undefined
          }
          key={row.id}
          onUseProxy={
            row.canUseProxy && !readOnly
              ? () => update.mutate({ providers: { [row.id]: "automatic" } })
              : undefined
          }
          row={row}
        />
      ))}
      <ProxySwitchRow
        {...recheck}
        description={
          testsAccounts || !status.has_management_key
            ? m.settings_providers_proxy_recheck_detail({}, { locale })
            : m.settings_providers_proxy_recheck_unavailable({}, { locale })
        }
        disabled={recheck.disabled || !testsAccounts}
        label={m.settings_providers_proxy_recheck({}, { locale })}
        name="recheck"
      />
      <ProxySwitchRow
        {...switchProps("resume_sessions", status.resume_sessions)}
        description={m.settings_providers_proxy_resume_detail({}, { locale })}
        label={m.settings_providers_proxy_resume({}, { locale })}
        name="resume"
      />
      <PanelBlock>
        {readOnly ? (
          <p
            className="text-form-label leading-normal text-muted-foreground"
            data-testid="settings-provider-proxy-read-only"
          >
            {m.settings_providers_proxy_read_only({}, { locale })}
          </p>
        ) : (
          <ProxyActions
            checking={check.isPending}
            disabled={busy}
            // The state keeps the reason of a refusal, so only another failure shows here.
            error={status.error ? undefined : check.error?.message}
            onCheck={
              status.enabled && view.notice?.step !== "check" ? () => check.mutate() : undefined
            }
            onDisconnect={onDisconnect}
            onEdit={() => onOpenForm("address")}
          />
        )}
      </PanelBlock>
    </>
  );
}

function PanelBlock({ children }: { children: ReactNode }) {
  return <div className="border-t border-line-soft px-4 py-3 first:border-t-0">{children}</div>;
}

function ProxyStateLine({
  status,
  view,
}: {
  status: ProviderProxyStatus;
  view: ProviderProxyStateView;
}) {
  const locale = useLocale();
  return (
    <span className="flex flex-col gap-1">
      <span
        className="font-mono text-mono-id wrap-anywhere"
        data-testid="settings-provider-proxy-address-value"
      >
        {status.base_url}
      </span>
      <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Pill
          aria-live="polite"
          data-state={status.state}
          data-testid="settings-provider-proxy-state"
          form="plain"
          tone={view.tone}
        >
          <Pill.Dot />
          {view.label}
        </Pill>
        {status.enabled && status.version ? (
          <span>{m.settings_providers_proxy_version({ version: status.version }, { locale })}</span>
        ) : null}
        {status.enabled && status.checked_at ? (
          <span>
            {m.settings_providers_checked({}, { locale })}
            <Time iso={status.checked_at} mode="relative" />
          </span>
        ) : null}
      </span>
      {status.enabled ? null : <span>{m.settings_providers_proxy_off_detail({}, { locale })}</span>}
    </span>
  );
}

function ProxyNotice({
  notice,
  checking,
  disabled,
  onStep,
}: {
  notice: ProviderProxyNotice;
  checking: boolean;
  disabled: boolean;
  onStep?: (step: ProviderProxyNotice["step"]) => void;
}) {
  return (
    <Alert data-testid="settings-provider-proxy-notice" role="status" variant={notice.tone}>
      <Icon as={TriangleAlert} />
      <AlertTitle>{notice.title}</AlertTitle>
      <AlertDescription>{notice.detail}</AlertDescription>
      {onStep ? (
        <AlertActions>
          <Button
            data-testid="settings-provider-proxy-notice-action"
            disabled={disabled}
            onClick={() => onStep(notice.step)}
            size="sm"
            type="button"
            variant="outline"
          >
            {notice.step === "check" && checking ? (
              <Spinner aria-hidden="true" className="size-3" />
            ) : null}
            {notice.stepLabel}
          </Button>
        </AlertActions>
      ) : null}
    </Alert>
  );
}

function ProxyProviderRow({
  row,
  error,
  disabled,
  onUseProxy,
}: {
  row: ProviderProxyRowView;
  error?: string;
  disabled: boolean;
  onUseProxy?: () => void;
}) {
  const locale = useLocale();
  return (
    <SettingRow
      control={
        onUseProxy ? (
          <Button
            data-testid={`settings-provider-proxy-use-${row.id}`}
            disabled={disabled}
            onClick={onUseProxy}
            size="sm"
            type="button"
            variant="secondary"
          >
            {m.settings_providers_proxy_use_proxy({}, { locale })}
          </Button>
        ) : undefined
      }
      data-testid={`settings-provider-proxy-provider-${row.id}`}
      description={
        <span className="flex flex-col gap-1">
          <span>{row.facts.join(" · ")}</span>
          {row.note ? <span>{row.note}</span> : null}
          {row.command ? (
            <code className="font-mono text-mono-id wrap-anywhere text-fg select-all">
              {row.command}
            </code>
          ) : null}
        </span>
      }
      error={error}
      label={row.name}
    />
  );
}

function ProxySwitchRow({
  name,
  label,
  description,
  error,
  checked,
  disabled,
  onChange,
}: {
  name: string;
  label: string;
  description: ReactNode;
  error?: string;
  checked: boolean;
  disabled: boolean;
  onChange: (next: boolean) => void;
}) {
  return (
    <SettingRow
      control={
        <Switch
          aria-label={label}
          checked={checked}
          data-testid={`settings-provider-proxy-${name}`}
          disabled={disabled}
          onCheckedChange={onChange}
        />
      }
      data-testid={`settings-provider-proxy-${name}-row`}
      description={description}
      error={error}
      label={label}
    />
  );
}

function ProxyActions({
  checking,
  disabled,
  error,
  onCheck,
  onEdit,
  onDisconnect,
}: {
  checking: boolean;
  disabled: boolean;
  error?: string;
  onCheck?: () => void;
  onEdit: () => void;
  onDisconnect: () => void;
}) {
  const locale = useLocale();
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        {onCheck ? (
          <Button
            data-testid="settings-provider-proxy-check"
            disabled={disabled}
            onClick={onCheck}
            size="sm"
            type="button"
            variant="secondary"
          >
            {checking ? <Spinner aria-hidden="true" className="size-3" /> : null}
            {m.settings_providers_proxy_check_now({}, { locale })}
          </Button>
        ) : null}
        <Button
          data-testid="settings-provider-proxy-edit"
          disabled={disabled}
          onClick={onEdit}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.settings_providers_proxy_edit({}, { locale })}
        </Button>
        <Button
          data-testid="settings-provider-proxy-disconnect"
          disabled={disabled}
          onClick={onDisconnect}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.settings_providers_proxy_disconnect({}, { locale })}
        </Button>
      </div>
      {error ? (
        <p className="text-form-hint wrap-anywhere text-destructive" role="alert">
          {error}
        </p>
      ) : null}
    </div>
  );
}
