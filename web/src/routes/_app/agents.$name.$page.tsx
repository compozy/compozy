import { createFileRoute } from "@tanstack/react-router";

import { validateAgentDetailSearch } from "@/systems/agent/lib/agent-detail-search";
import { createOsRouteSync } from "@/systems/os";

/** A focused page of the agent: Instructions, Heartbeat, Memory, Where it works, or Deliveries. */
export const Route = createFileRoute("/_app/agents/$name/$page")({
  validateSearch: validateAgentDetailSearch,
  loaderDeps: ({ search }) => ({ workspace: search.workspace, profile: search.profile }),
  loader: async ({ context, params, deps }) =>
    (await import("./-agents-preload")).preloadAgentSettingsRoute(
      context.queryClient,
      params.name,
      deps.workspace,
      deps.profile
    ),
  component: createOsRouteSync("agents"),
});
