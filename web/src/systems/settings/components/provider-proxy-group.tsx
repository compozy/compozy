import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent, type Ref } from "react";

import { Button, ConfirmDialog, SkeletonText } from "@compozy/ui";
import type { ProviderProxyStatus } from "@/systems/provider-usage";

import { useProviderProxyPanel } from "../hooks/use-provider-proxy-panel";
import {
  useDisconnectProviderProxy,
  useSettingsProviderProxy,
} from "../hooks/use-settings-provider-proxy";
import { isProviderProxySaved } from "../lib/provider-proxy";
import type { ProviderProxyField } from "../lib/provider-proxy-error";
import type { ProviderProxyTarget } from "../lib/provider-proxy-target";
import type { SettingsProviderEntry } from "../types";
import { ProviderProxyConnection } from "./provider-proxy-connection";
import { ProviderProxyDialog } from "./provider-proxy-dialog";
import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";

export interface ProviderProxyGroupProps {
  providers: readonly SettingsProviderEntry[];
  /** This client is not the local operator. The daemon refuses each change from it. */
  readOnly?: boolean;
  /** The part that a link opened, until the group shows it. */
  target?: ProviderProxyTarget;
  onTargetShown?: () => void;
  /** The group can take focus, so a link from a card or from Usage lands on it. */
  ref?: Ref<HTMLDivElement>;
  /** Scrolls to the group. The page owns the scroll area. */
  onReveal?: () => void;
}

/** The connection to the operator's own CLIProxyAPI: state, routes, and the two return switches. */
export function ProviderProxyGroup({
  providers,
  readOnly = false,
  target,
  onTargetShown,
  onReveal,
  ref,
}: ProviderProxyGroupProps) {
  const locale = useLocale();
  const proxy = useSettingsProviderProxy();
  const panel = useProviderProxyPanel();
  const status = proxy.data;
  const settled = !proxy.isPending;

  const show = useEffectEvent((shown: ProviderProxyTarget) => {
    onReveal?.();
    if (shown === "management-key" && status && !readOnly) {
      panel.openForm(isProviderProxySaved(status) ? "management_key" : "address");
    }
    onTargetShown?.();
  });
  useEffect(() => {
    if (target !== undefined && settled) show(target);
  }, [target, settled]);

  return (
    <div
      className="scroll-mt-4 outline-none"
      data-testid="settings-provider-proxy-region"
      ref={ref}
      tabIndex={-1}
    >
      <SettingsGroup
        data-testid="settings-provider-proxy"
        title={m.settings_providers_proxy_group({}, { locale })}
      >
        <ProviderProxyContent
          error={proxy.error}
          onOpenDisconnect={panel.openDisconnect}
          onOpenForm={panel.openForm}
          onRetry={() => void proxy.refetch()}
          providers={providers}
          readOnly={readOnly}
          status={status}
        />
      </SettingsGroup>
      {status && panel.view.kind === "form" ? (
        <ProviderProxyDialog
          field={panel.view.field}
          onClose={panel.close}
          providers={providers}
          status={status}
        />
      ) : null}
      <ProviderProxyDisconnectDialog
        onClose={panel.close}
        open={panel.view.kind === "disconnect"}
      />
    </div>
  );
}

function ProviderProxyContent({
  status,
  error,
  providers,
  readOnly,
  onRetry,
  onOpenForm,
  onOpenDisconnect,
}: {
  status: ProviderProxyStatus | undefined;
  error: Error | null;
  providers: readonly SettingsProviderEntry[];
  readOnly: boolean;
  onRetry: () => void;
  onOpenForm: (field: ProviderProxyField) => void;
  onOpenDisconnect: () => void;
}) {
  const locale = useLocale();
  if (!status) {
    return (
      <SettingRow
        control={
          error ? (
            <Button onClick={onRetry} size="sm" type="button" variant="secondary">
              {m.settings_providers_try_again({}, { locale })}
            </Button>
          ) : undefined
        }
        data-testid="settings-provider-proxy-loading"
        error={error?.message}
        label={
          error ? (
            m.settings_providers_proxy_enabled({}, { locale })
          ) : (
            <SkeletonText className="w-56" />
          )
        }
      />
    );
  }
  if (!isProviderProxySaved(status)) {
    return (
      <SettingRow
        control={
          readOnly ? undefined : (
            <Button
              data-testid="settings-provider-proxy-connect"
              onClick={() => onOpenForm("address")}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.settings_providers_proxy_connect({}, { locale })}
            </Button>
          )
        }
        data-testid="settings-provider-proxy-intro"
        description={readOnly ? m.settings_providers_proxy_read_only({}, { locale }) : undefined}
        label={m.settings_providers_proxy_intro({}, { locale })}
      />
    );
  }
  return (
    <ProviderProxyConnection
      onDisconnect={onOpenDisconnect}
      onOpenForm={onOpenForm}
      providers={providers}
      readOnly={readOnly}
      status={status}
    />
  );
}

function ProviderProxyDisconnectDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const locale = useLocale();
  const disconnect = useDisconnectProviderProxy();
  const close = () => {
    if (disconnect.isPending) return;
    disconnect.reset();
    onClose();
  };
  return (
    <ConfirmDialog
      cancelLabel={m.settings_providers_proxy_cancel({}, { locale })}
      confirmButtonProps={{ "data-testid": "settings-provider-proxy-disconnect-confirm" }}
      confirmLabel={m.settings_providers_proxy_disconnect_confirm({}, { locale })}
      contentProps={{ "data-testid": "settings-provider-proxy-disconnect-dialog" }}
      description={m.settings_providers_proxy_disconnect_detail({}, { locale })}
      error={disconnect.error?.message}
      isPending={disconnect.isPending}
      onConfirm={() => disconnect.mutate(undefined, { onSuccess: onClose })}
      onOpenChange={next => {
        if (!next) close();
      }}
      open={open}
      title={m.settings_providers_proxy_disconnect_title({}, { locale })}
      tone="destructive"
    />
  );
}
