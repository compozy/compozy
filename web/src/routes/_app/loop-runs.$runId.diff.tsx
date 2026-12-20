import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import { validateLoopRunDiffSearch } from "@/systems/loops";

import type { TopbarRouteContext } from "@/types/topbar";
import { createOsRouteSync } from "@/systems/os";

export const Route = createFileRoute("/_app/loop-runs/$runId/diff")({
  beforeLoad: (): { topbar: TopbarRouteContext } => ({
    topbar: {
      crumb: {
        get label() {
          return m.web_routes_compare({}, { locale: getLocale() });
        },
      },
    },
  }),

  loaderDeps: ({ search }) => ({
    against_generation: search.against_generation,
    against_run: search.against_run,
    generation: search.generation,
    workspace: search.workspace,
  }),
  loader: async ({ context, deps, params }) =>
    (await import("./-loops-preload")).preloadLoopRunDiffRoute(
      context.queryClient,
      params.runId,
      deps
    ),
  validateSearch: validateLoopRunDiffSearch,
  component: createOsRouteSync("loops"),
});
