import * as shell from "@compozy/i18n/messages/shell";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle, RefreshCw } from "@compozy/ui/icons";

import { Button, Empty, Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@compozy/ui";
import { useDeferredComponent } from "@/hooks/use-deferred-component";
import { deferComponent } from "@/lib/defer-component";
import { ProviderUsageTrayItem, type ProviderUsagePanelProps } from "@/systems/provider-usage";
import { ProviderUsagePanelSkeleton } from "@/systems/provider-usage/skeleton";

import type { ProviderUsageSurfaceModel } from "../../hooks/use-provider-usage-surface";
import { OsWindowErrorBoundary } from "../os-window-error-boundary";

// The panel is large and the shell needs only its tray item. The first hover or focus loads it.
const DeferredUsagePanel = deferComponent(() =>
  import("@/systems/provider-usage/components/provider-usage-panel").then(
    module => module.ProviderUsagePanel
  )
);

function warmUsagePanel() {
  // The popover reports a failure when it opens, and it asks for the code again.
  void DeferredUsagePanel.load().catch(() => undefined);
}

/** The panel, or its loading shape under the same title until its code arrives. */
function LoadedUsagePanel(props: ProviderUsagePanelProps) {
  const { component: Panel } = useDeferredComponent(DeferredUsagePanel);
  return Panel ? (
    <Panel {...props} />
  ) : (
    <ProviderUsagePanelSkeleton className={props.className} title={props.title} />
  );
}

/** Takes the place of a panel that did not load. It names the popover, as the panel does. */
function UsagePanelFailure({ title }: { title: string }) {
  const locale = useLocale();
  return (
    <Empty
      action={
        <Button
          onClick={() => window.location.reload()}
          size="sm"
          type="button"
          variant="secondary"
        >
          <RefreshCw aria-hidden="true" data-icon="inline-start" />
          {shell.shell_reload({}, { locale })}
        </Button>
      }
      className="px-6 py-8"
      description={shell.shell_reload_compozy_os_to_try_again({}, { locale })}
      icon={AlertTriangle}
      role="alert"
      title={<PopoverTitle>{title}</PopoverTitle>}
    />
  );
}

/** Keeps a failure of the panel in the popover, so the menu bar stays. */
function UsagePanel(props: Omit<ProviderUsagePanelProps, "title">) {
  const locale = useLocale();
  const name = m.shell_apps_usage({}, { locale });
  return (
    <OsWindowErrorBoundary
      fallback={<UsagePanelFailure title={shell.shell_couldnt_open({ title: name }, { locale })} />}
      title={name}
    >
      <LoadedUsagePanel title={<PopoverTitle>{name}</PopoverTitle>} {...props} />
    </OsWindowErrorBoundary>
  );
}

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
            panelOpen={open}
            className={triggerClassName}
            onFocus={warmUsagePanel}
            onPointerEnter={warmUsagePanel}
          />
        }
      />
      <PopoverContent
        align="end"
        className="max-h-[min(42rem,calc(100dvh-4rem))] w-110 max-w-[calc(100vw-1rem)] gap-0 overflow-hidden p-0"
        data-testid="os-usage-popover"
      >
        <UsagePanel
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
