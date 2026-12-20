import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { createOsRouteSync } from "@/systems/os";
import { validateVaultSearch } from "@/systems/vault";

export const Route = createFileRoute("/_app/vault")({
  beforeLoad: (): { topbar: TopbarRouteContext } => ({
    topbar: {
      crumb: {
        get label() {
          return m.web_routes_vault({}, { locale: getLocale() });
        },
        to: "/vault",
      },
    },
  }),
  validateSearch: validateVaultSearch,
  loaderDeps: ({ search }) => ({ namespace: search.namespace, prefix: search.q }),
  loader: async ({ context, deps }) =>
    (await import("./-vault-preload")).preloadVaultRoute(context.queryClient, deps),
  component: createOsRouteSync("vault"),
});
