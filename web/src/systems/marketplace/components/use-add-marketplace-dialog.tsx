import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/marketplace";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { toast } from "@compozy/ui";

import type { MarketplaceSource } from "../types";
import { AddMarketplaceDialog } from "./add-marketplace-dialog";
import { pluralPlugins } from "./add-marketplace-model";

export interface AddMarketplaceDialogController {
  dialog: React.ReactNode;
  isOpen: boolean;
  open: () => void;
}

/**
 * The one entry point for registering a plugin marketplace, shared by Add ▾ in Browse and by
 * Settings › Marketplace. Success closes the dialog and offers "Show in Marketplace" through the
 * router, which the OS shell resolves to the Marketplace window wherever the dialog was opened.
 */
export function useAddMarketplaceDialog(): AddMarketplaceDialogController {
  const locale = useLocale();

  const [isOpen, setIsOpen] = useState(false);
  const navigate = useNavigate();

  const announce = (source: MarketplaceSource) => {
    toast.success(m.marketplace_name_added({ name: source.name }, { locale }), {
      description: m.marketplace_value_listed_installable_can_be_installed(
        {
          value: pluralPlugins(source.plugins, locale),
          installable: source.installable,
        },
        { locale }
      ),
      action: {
        label: m.marketplace_show_in_marketplace({}, { locale }),
        onClick: () => void navigate({ search: {}, to: "/marketplace" }),
      },
    });
  };

  return {
    dialog: <AddMarketplaceDialog onAdded={announce} onOpenChange={setIsOpen} open={isOpen} />,
    isOpen,
    open: () => setIsOpen(true),
  };
}
