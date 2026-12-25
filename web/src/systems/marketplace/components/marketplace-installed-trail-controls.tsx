import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { MoreHorizontal } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Spinner,
  StatusDot,
  Switch,
} from "@compozy/ui";

import { RemoveExtensionDialog, type InstalledExtensionView } from "@/systems/extensions";

import {
  installedDetailSearch,
  installedDisplayName,
  installedEntryId,
} from "../lib/marketplace-installed-view";
import { formatMarketplaceVersion } from "./marketplace-ui";

interface MarketplaceInstalledTrailProps {
  item: InstalledExtensionView;
  pending?: boolean;
  /** Search kept on the detail link so Back returns here with the query intact. */
  query?: string;
  /** Rows that provide an MCP server read their live definition only while this is on. */
  liveDataEnabled?: boolean;
  onUpdate: (item: InstalledExtensionView) => void;
  onToggleEnabled: (item: InstalledExtensionView, enabled: boolean) => void;
}

interface MarketplaceInstalledTrailControlsProps extends MarketplaceInstalledTrailProps {
  /** Replaces the default readiness word (status word · Authorize · runtime name). */
  leading?: ReactNode;
  /** Extra overflow items between View details and Remove. */
  menuItems?: ReactNode;
  onMenuOpenChange?: (open: boolean) => void;
}

/** The shared row controls: readiness · update · switch · overflow · typed-name remove. */
function MarketplaceInstalledTrailControls({
  item,
  pending = false,
  query,
  leading,
  menuItems,
  onMenuOpenChange,
  onUpdate,
  onToggleEnabled,
}: MarketplaceInstalledTrailControlsProps) {
  const locale = useLocale();

  const [removing, setRemoving] = useState(false);
  const { extension } = item;
  const name = installedDisplayName(item);
  const isDevOverlay = extension.dev === true;
  const detailLink = {
    params: { entryId: installedEntryId(item) },
    search: { ...installedDetailSearch(item), from: "installed" as const, q: query || undefined },
    to: "/marketplace/$entryId" as const,
  };

  return (
    <>
      {leading !== undefined ? (
        leading
      ) : extension.missing_inputs.length > 0 ? (
        <span
          className="inline-flex items-center gap-1.5 text-eyebrow font-medium whitespace-nowrap text-muted-foreground"
          data-testid={`marketplace-installed-needs-configuration-${extension.name}`}
        >
          <StatusDot aria-hidden="true" size="sm" tone="warning" />
          {m.marketplace_needs_configuration({}, { locale })}
        </span>
      ) : null}
      <MarketplaceInstalledUpdate item={item} pending={pending} onUpdate={onUpdate} />
      <div className="flex shrink-0 items-center gap-3">
        <MarketplaceInstalledSwitchWord enabled={extension.enabled} />
        <Switch
          aria-label={
            isDevOverlay
              ? m.marketplace_turn_on_name_managed_on_the_published_extension({ name }, { locale })
              : m.marketplace_enable_name({ name }, { locale })
          }
          checked={extension.enabled}
          data-testid={`marketplace-installed-switch-${extension.name}`}
          disabled={pending || isDevOverlay}
          onCheckedChange={checked => onToggleEnabled(item, checked)}
          size="sm"
        />
        <DropdownMenu onOpenChange={onMenuOpenChange}>
          <DropdownMenuTrigger
            render={
              <Button
                aria-haspopup="menu"
                aria-label={m.marketplace_more_for_name({ name }, { locale })}
                data-testid={`marketplace-installed-more-${extension.name}`}
                disabled={pending}
                size="icon-sm"
                type="button"
                variant="quiet"
              />
            }
          >
            <MoreHorizontal aria-hidden="true" className="size-3.5" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem render={<Link {...detailLink} />}>
              {m.marketplace_view_details({}, { locale })}
            </DropdownMenuItem>
            {menuItems}
            <DropdownMenuSeparator />
            <DropdownMenuItem
              className="text-destructive"
              data-testid={`marketplace-installed-remove-${extension.name}`}
              onClick={() => setRemoving(true)}
            >
              {isDevOverlay
                ? m.marketplace_unlink_local_copy({}, { locale })
                : m.marketplace_remove({}, { locale })}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <RemoveExtensionDialog
        canRemovePermanently
        displayName={name}
        extension={extension}
        onOpenChange={setRemoving}
        open={removing}
      />
    </>
  );
}

export { MarketplaceInstalledTrailControls };
export type { MarketplaceInstalledTrailControlsProps, MarketplaceInstalledTrailProps };

/** Both words share one cell, so the longer one sizes the slot and a toggle never moves the row. */
function MarketplaceInstalledSwitchWord({ enabled }: { enabled: boolean }) {
  const locale = useLocale();

  return (
    <span
      aria-hidden="true"
      className="grid text-end text-eyebrow whitespace-nowrap text-subtle *:col-start-1 *:row-start-1"
    >
      <span className={enabled ? undefined : "invisible"}>{m.marketplace_on({}, { locale })}</span>
      <span className={enabled ? "invisible" : undefined}>{m.marketplace_off({}, { locale })}</span>
    </span>
  );
}

function MarketplaceInstalledUpdate({
  item,
  pending,
  onUpdate,
}: Pick<MarketplaceInstalledTrailControlsProps, "item" | "pending" | "onUpdate">) {
  const locale = useLocale();

  const { extension } = item;
  const name = installedDisplayName(item);
  const isDevOverlay = extension.dev === true;
  const targetVersion = formatMarketplaceVersion(item.listing?.version ?? extension.remote_version);
  return (
    <>
      {item.updateAvailable && !isDevOverlay ? (
        // One flex item, so a narrow row wraps the version and its button together.
        <span className="inline-flex shrink-0 items-center gap-2">
          {targetVersion ? (
            <span className="font-mono text-mono-id text-faint tabular-nums">{targetVersion}</span>
          ) : null}
          <Button
            aria-label={m.marketplace_update_name({ name }, { locale })}
            data-testid={`marketplace-installed-update-${extension.name}`}
            disabled={pending}
            onClick={() => onUpdate(item)}
            size="sm"
            type="button"
            variant="neutral"
          >
            {pending ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
            {pending
              ? m.marketplace_updating({}, { locale })
              : m.marketplace_update({}, { locale })}
          </Button>
        </span>
      ) : null}
    </>
  );
}
