import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { Cable, ChevronDown, FolderOpen, Plus, Store } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@compozy/ui";
import { GithubLogo } from "@compozy/ui/logos";

import type { ExtensionInstallSource } from "./extension-install-model";

interface MarketplaceAddMenuProps {
  onInstall: (source: ExtensionInstallSource) => void;
  /** Opens the shared plugin-marketplace dialog (the third door, after the two installers). */
  onAddMarketplace: () => void;
  /** Opens the MCP server editor; Browse wires it, pages without the MCPs view leave it out. */
  onAddMCPServer?: () => void;
}

/**
 * The one head door for things the catalog does not carry yet: install an extension from a GitHub
 * release or a local build through the production install dialog, or register a plugin
 * marketplace so its plugins list under their own section, or add an MCP server by hand.
 */
function MarketplaceAddMenu({
  onInstall,
  onAddMarketplace,
  onAddMCPServer,
}: MarketplaceAddMenuProps) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={m.marketplace_add({}, { locale })}
            data-testid="marketplace-add"
            size="sm"
            type="button"
            variant="secondary"
          />
        }
      >
        <Plus aria-hidden="true" />
        {m.marketplace_add({}, { locale })}
        <ChevronDown aria-hidden="true" className="size-3 text-subtle" data-icon="inline-end" />
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        className="w-auto min-w-64"
        data-testid="marketplace-add-menu"
      >
        <DropdownMenuItem data-testid="marketplace-add-github" onClick={() => onInstall("github")}>
          <GithubLogo aria-hidden="true" className="size-4 text-muted-foreground" />
          {m.marketplace_install_extension_from_github({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuItem
          data-testid="marketplace-add-local"
          onClick={() => onInstall("local_path")}
        >
          <FolderOpen aria-hidden="true" className="size-4 text-muted-foreground" />
          {m.marketplace_install_extension_from_a_local_build({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem data-testid="marketplace-add-marketplace" onClick={onAddMarketplace}>
          <Store aria-hidden="true" className="size-4 text-muted-foreground" />
          {m.marketplace_add_plugin_marketplace({}, { locale })}
        </DropdownMenuItem>
        {onAddMCPServer ? (
          <DropdownMenuItem data-testid="marketplace-add-mcp-server" onClick={onAddMCPServer}>
            <Cable aria-hidden="true" className="size-4 text-muted-foreground" />
            {m.marketplace_add_mcp_server_2({}, { locale })}
          </DropdownMenuItem>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export { MarketplaceAddMenu };
export type { MarketplaceAddMenuProps };
