import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Gauge } from "@compozy/ui/icons";

import { useTopbarSlot } from "@compozy/ui";
import { ProviderUsagePanel } from "@/systems/provider-usage";

import { useCurrentWindowFocused } from "../../hooks/use-focused-session-id";
import { useProviderUsageSurface } from "../../hooks/use-provider-usage-surface";
import { USAGE_WINDOW_FRAME } from "./usage-window-frame";

/**
 * The Usage app: the menu bar popover's panel, live from the same profile
 * stream, with the sign-ins and their reset windows side by side when the
 * window has the room. Search and refresh answer the keyboard here only.
 */
export function UsageWindow() {
  const locale = useLocale();
  const surface = useProviderUsageSurface();
  const focused = useCurrentWindowFocused();
  const { usage, actions } = surface;
  useTopbarSlot({ glyph: <Gauge />, crumb: m.shell_apps_usage({}, { locale }) });

  return (
    <div data-testid="os-usage-app" className={USAGE_WINDOW_FRAME}>
      <ProviderUsagePanel
        title={
          <h1 className="text-item-title font-medium text-fg-strong">
            {m.shell_apps_usage({}, { locale })}
          </h1>
        }
        wide
        shortcuts={focused}
        viewModel={usage.viewModel}
        loading={usage.loading}
        daemonUnavailable={usage.daemonUnavailable}
        errorMessage={usage.errorMessage}
        onRetry={usage.retry}
        onRefresh={actions.refreshAll}
        refreshing={actions.refreshing}
        onAction={actions.runAction}
        pendingProviderIds={actions.pendingProviderIds}
        isMacHost={surface.isMacHost}
        remoteClient={surface.remoteClient}
        onOpenSettings={surface.openSettings}
        connection={surface.connection}
        onOpenProxySettings={surface.openProxySettings}
        onAddManagementKey={surface.addManagementKey}
        className="flex-1"
      />
    </div>
  );
}
