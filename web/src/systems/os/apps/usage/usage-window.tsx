import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Gauge } from "@compozy/ui/icons";

import { useTopbarSlot } from "@compozy/ui";
import { ProviderUsagePanel } from "@/systems/provider-usage";

import { useProviderUsageSurface } from "../../hooks/use-provider-usage-surface";
import { USAGE_WINDOW_FRAME } from "./usage-window-frame";

/**
 * The Usage app: every target as a collapsed row, live from the same profile
 * stream as the tray, under a slim freshness + Refresh row (the window chrome
 * carries the title), with a link to the provider usage settings.
 * Feature-off renders the panel's turned-off state with that same link.
 */
export function UsageWindow() {
  const locale = useLocale();
  const surface = useProviderUsageSurface();
  const { usage, actions } = surface;
  useTopbarSlot({ glyph: <Gauge />, crumb: m.shell_apps_usage({}, { locale }) });

  return (
    <div data-testid="os-usage-app" className={USAGE_WINDOW_FRAME}>
      <ProviderUsagePanel
        chrome="window"
        title={m.shell_apps_usage({}, { locale })}
        viewModel={usage.viewModel}
        loading={usage.loading}
        daemonUnavailable={usage.daemonUnavailable}
        errorMessage={usage.errorMessage}
        onRefresh={actions.refreshAll}
        refreshing={actions.refreshing}
        onAction={actions.runAction}
        pendingProviderIds={actions.pendingProviderIds}
        isMacHost={surface.isMacHost}
        remoteClient={surface.remoteClient}
        onOpenSettings={surface.openSettings}
        className="flex-1"
      />
    </div>
  );
}
