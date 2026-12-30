import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";

import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@compozy/ui";
import { ProviderUsagePanel, ProviderUsageTrayItem } from "@/systems/provider-usage";

import type { ProviderUsageSurfaceModel } from "../../hooks/use-provider-usage-surface";

export interface MenubarUsagePopoverProps {
  surface: ProviderUsageSurfaceModel;
  /** The tray icon-button footprint, owned by the menubar. */
  triggerClassName: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/**
 * The tray's Usage item and its popover. The item is the trigger; opening asks
 * the daemon for a background refresh of rows older than 60 s while the cached
 * rows render at once. The destinations close the popover before the window
 * opens.
 */
export function MenubarUsagePopover({
  surface,
  triggerClassName,
  open,
  onOpenChange,
}: MenubarUsagePopoverProps) {
  const locale = useLocale();
  const { usage, actions } = surface;
  const viewModel = usage.viewModel;
  const close = (then: () => void) => () => {
    onOpenChange(false);
    then();
  };

  return (
    <Popover
      open={open}
      onOpenChange={next => {
        if (next) surface.openRefresh();
        onOpenChange(next);
      }}
    >
      <PopoverTrigger
        render={
          <ProviderUsageTrayItem
            viewModel={viewModel}
            loading={usage.loading}
            daemonUnavailable={usage.daemonUnavailable}
            connection={surface.connection}
            panelOpen={open}
            className={triggerClassName}
          />
        }
      />
      <PopoverContent
        align="end"
        className="max-h-[min(42rem,calc(100dvh-4rem))] w-110 max-w-[calc(100vw-1rem)] gap-0 overflow-hidden p-0"
        data-testid="os-usage-popover"
      >
        <ProviderUsagePanel
          title={<PopoverTitle>{m.shell_apps_usage({}, { locale })}</PopoverTitle>}
          viewModel={viewModel}
          loading={usage.loading}
          daemonUnavailable={usage.daemonUnavailable}
          errorMessage={usage.errorMessage}
          onRetry={usage.retry}
          onRefresh={actions.refreshAll}
          refreshing={actions.refreshing}
          onAction={(providerId, action) => {
            // Settings opens in its own window; the popover gets out of the way.
            if (action === "configure") onOpenChange(false);
            actions.runAction(providerId, action);
          }}
          pendingProviderIds={actions.pendingProviderIds}
          isMacHost={surface.isMacHost}
          remoteClient={surface.remoteClient}
          onOpenUsage={close(surface.openUsage)}
          onOpenSettings={close(surface.openSettings)}
          connection={surface.connection}
          onOpenProxySettings={close(surface.openProxySettings)}
          onAddManagementKey={close(surface.addManagementKey)}
          className="flex-1"
        />
      </PopoverContent>
    </Popover>
  );
}
