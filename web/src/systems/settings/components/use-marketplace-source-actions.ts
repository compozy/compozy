import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { toast } from "@compozy/ui";

import {
  marketplaceErrorMessage,
  useRefreshMarketplaceSource,
  useRemoveMarketplaceSource,
  useUpdateMarketplaceSource,
} from "@/systems/marketplace";

/**
 * Row actions over the canonical source mutations: a switch patches `enabled`, Try again / Refresh
 * now reads the document again, Remove asks first. Each failure lands as a toast naming the
 * daemon's message; the rows keep rendering the last authoritative list.
 */
export function useMarketplaceSourceActions() {
  const locale = useLocale();

  const update = useUpdateMarketplaceSource();
  const refresh = useRefreshMarketplaceSource();
  const remove = useRemoveMarketplaceSource();
  const [removing, setRemoving] = useState<string | null>(null);

  const pendingNames = new Set<string>();
  if (update.isPending && update.variables) pendingNames.add(update.variables.name);
  if (refresh.isPending && refresh.variables) pendingNames.add(refresh.variables);
  if (remove.isPending && remove.variables) pendingNames.add(remove.variables);

  return {
    isPending: (name: string) => pendingNames.has(name),
    toggle: (name: string, enabled: boolean) => {
      update.mutate(
        { name, body: { enabled } },
        {
          onError: error => {
            toast.error(
              marketplaceErrorMessage(
                error,
                enabled
                  ? m.settings_forms_could_not_turn_on_name({ name }, { locale })
                  : m.settings_forms_could_not_turn_off_name({ name }, { locale })
              )
            );
          },
        }
      );
    },
    refresh: (name: string) => {
      refresh.mutate(name, {
        onSuccess: ({ source }) => {
          if (source.state === "degraded") {
            toast.warning(m.settings_forms_could_not_refresh_name({ name }, { locale }), {
              description: source.error ?? source.error_class ?? undefined,
            });
          }
        },
        onError: error => {
          toast.error(
            marketplaceErrorMessage(
              error,
              m.settings_forms_could_not_refresh_name({ name }, { locale })
            )
          );
        },
      });
    },
    removing,
    askRemove: (name: string) => {
      remove.reset();
      setRemoving(name);
    },
    cancelRemove: () => {
      remove.reset();
      setRemoving(null);
    },
    confirmRemove: () => {
      if (removing === null) return;
      const name = removing;
      remove.mutate(name, {
        onSuccess: () => {
          setRemoving(null);
          toast.success(m.settings_forms_name_removed({ name }, { locale }), {
            description: m.settings_forms_extensions_you_installed_from_it_stay_installed(
              {},
              { locale }
            ),
          });
        },
      });
    },
    removeError:
      remove.error && removing !== null
        ? marketplaceErrorMessage(
            remove.error,
            m.settings_forms_could_not_remove_removing({ removing }, { locale })
          )
        : null,
    isRemoving: remove.isPending,
  };
}

export type MarketplaceSourceActions = ReturnType<typeof useMarketplaceSourceActions>;
