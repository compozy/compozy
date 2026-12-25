import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Button, DropdownMenuItem, Spinner } from "@compozy/ui";

import {
  deriveMCPAuthFilter,
  MCPOverrideEditor,
  MCPSignInPopover,
  useMCPDefinitionAuthorization,
  useMCPOverrideEditor,
  type SettingsMCPServerEntry,
} from "@/systems/settings";

import { useMarketplaceExtensionMCPServer } from "../hooks/use-marketplace-detail-mcp-server";
import { installedDisplayName } from "../lib/marketplace-installed-view";
import {
  MarketplaceInstalledTrailControls,
  type MarketplaceInstalledTrailProps,
} from "./marketplace-installed-trail-controls";
import { installedExtensionServerStatus } from "./marketplace-server-status";
import { MarketplaceServerStatusWord } from "./marketplace-server-status-word";

/**
 * Installed trail for an extension that provides an MCP server: the daemon's status word
 * (Needs configuration wins, then the server needing authorization), Authorize targeting exactly
 * that owner-qualified definition, the allocated runtime name when it differs from the logical
 * name, and Edit configuration in the overflow. The live Settings definition is read only when a
 * control needs it — authorization pending, or the overflow opened — never for every row.
 */
function MarketplaceInstalledServerTrail(props: MarketplaceInstalledTrailProps) {
  const locale = useLocale();

  const { item, pending = false, liveDataEnabled = true } = props;
  const { extension } = item;
  const [menuOpened, setMenuOpened] = useState(false);
  const resolved = installedExtensionServerStatus(extension, locale);
  const target = resolved?.server ?? extension.mcp_servers[0];
  const published = Boolean(target?.runtime_name?.trim());
  const needsAuthorization = resolved?.status.key === "needs_authorization";
  const live = useMarketplaceExtensionMCPServer(
    target,
    liveDataEnabled && published && (needsAuthorization || menuOpened)
  );
  const authorization = useMCPDefinitionAuthorization();
  const override = useMCPOverrideEditor();

  return (
    <>
      <MarketplaceInstalledTrailControls
        {...props}
        leading={
          <MarketplaceInstalledServerLeading
            item={item}
            resolved={resolved}
            target={target}
            live={live}
            pending={pending}
            onAuthorize={(entry, trigger) => {
              const filter = deriveMCPAuthFilter(entry);
              if (filter) authorization.authorize.requestAuthorize(filter, entry, trigger);
            }}
          />
        }

        menuItems={
          published ? (
            <DropdownMenuItem
              data-testid={`marketplace-installed-edit-server-${extension.name}`}
              disabled={!live.server}
              onClick={() => {
                if (live.server) override.openEdit(live.server);
              }}
            >
              {m.marketplace_edit_server_configuration({}, { locale })}
            </DropdownMenuItem>
          ) : null
        }
        onMenuOpenChange={open => {
          if (open) setMenuOpened(true);
        }}
      />
      <MCPSignInPopover authorize={authorization.authorize} server={authorization.server} />
      {override.editorProps ? <MCPOverrideEditor {...override.editorProps} /> : null}
    </>
  );
}

export { MarketplaceInstalledServerTrail };

function MarketplaceInstalledServerLeading({
  item,
  resolved,
  target,
  live,
  pending,
  onAuthorize,
}: {
  item: MarketplaceInstalledTrailProps["item"];
  resolved: ReturnType<typeof installedExtensionServerStatus>;
  target: MarketplaceInstalledTrailProps["item"]["extension"]["mcp_servers"][number] | undefined;
  live: ReturnType<typeof useMarketplaceExtensionMCPServer>;
  pending: boolean;
  onAuthorize: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
}) {
  const locale = useLocale();

  const { extension } = item;
  const published = Boolean(target?.runtime_name?.trim());
  const needsAuthorization = resolved?.status.key === "needs_authorization";
  const name = installedDisplayName(item);
  const statusTestId =
    resolved?.status.key === "needs_configuration"
      ? `marketplace-installed-needs-configuration-${extension.name}`
      : `marketplace-installed-server-status-${extension.name}`;
  if (!resolved) return null;
  return (
    // One flex item, so a narrow row wraps the status and the action that repairs it together.
    <span className="inline-flex min-w-0 flex-wrap items-center justify-end gap-2">
      <MarketplaceServerStatusWord data-testid={statusTestId} view={resolved.status} />
      {needsAuthorization && published && target ? (
        <Button
          aria-label={m.marketplace_authorize_name_for_name2(
            { name: target.name, name2: name },
            { locale }
          )}
          data-testid={`marketplace-installed-authorize-${extension.name}`}
          disabled={pending || !live.server}
          onClick={event => {
            const entry = live.server;
            if (entry) onAuthorize(entry, event.currentTarget);
          }}
          size="sm"
          type="button"
          variant="neutral"
        >
          {live.query.isPending && !live.server ? (
            <Spinner aria-hidden="true" className="size-3.5" />
          ) : null}
          {m.marketplace_authorize({}, { locale })}
        </Button>
      ) : null}
    </span>
  );
}
