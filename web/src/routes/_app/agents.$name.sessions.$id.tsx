import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute, redirect } from "@tanstack/react-router";
import { toast } from "@compozy/ui";

import { SessionWorkspaceSwitchRouteDecision } from "./-session-workspace-switch";
import { createOsRouteSync } from "@/systems/os";
import { consumeSessionFindSearch, validateSessionDeepLinkSearch } from "@/systems/session";

const SessionRouteSync = createOsRouteSync("session");

export const Route = createFileRoute("/_app/agents/$name/sessions/$id")({
  beforeLoad: ({ params, preload, search }) => {
    // The keys go before the window learns the route, so a saved layout never has them.
    const rest = preload
      ? null
      : consumeSessionFindSearch(search, { computerId: search.computer, sessionId: params.id });
    if (rest !== null) {
      throw redirect({ to: "/agents/$name/sessions/$id", params, search: rest, replace: true });
    }
    return {
      topbar: {
        crumb: {
          get label() {
            return m.web_routes_session({}, { locale: getLocale() });
          },
        },
      },
    };
  },
  validateSearch: validateSessionDeepLinkSearch,
  loaderDeps: ({ search }) => ({
    workspaceSwitch: search.workspaceSwitch,
    workspace: search.workspace,
    computer: search.computer,
  }),
  loader: async ({ context, params, deps, preload }) => {
    const { prefetchAgentSessionRoute } = await import("./-agent-session-route-loader");
    const data = await prefetchAgentSessionRoute({
      queryClient: context.queryClient,
      sessionId: params.id,
      computerId: deps.computer,
      workspaceHint: deps.workspace,
    });
    // The All projects desktop binds the window to the session's own scope.
    if (!preload && data.status === "loaded" && data.binding && deps.workspace !== data.binding) {
      throw redirect({
        to: "/agents/$name/sessions/$id",
        params,
        // Only the binding changes: a board drawer the link opened stays open.
        search: prev => ({ ...prev, workspace: data.binding }),
        replace: true,
      });
    }
    if (preload || data.status === "loaded") {
      return data;
    }
    // The URL owns whether the confirmation is open, so a foreign deep link canonicalizes into it.
    if (data.status === "foreign" && deps.workspaceSwitch !== "declined") {
      if (deps.workspaceSwitch !== "confirm") {
        throw redirect({
          to: "/agents/$name/sessions/$id",
          params,
          search: { workspaceSwitch: "confirm" },
          replace: true,
        });
      }
      return data;
    }
    toast.error(m.web_routes_session_not_found({}, { locale: getLocale() }));
    throw redirect({
      to: "/agents/$name",
      params: { name: params.name },
      replace: true,
    });
  },
  component: AgentSessionRoute,
});

function AgentSessionRoute() {
  const data = Route.useLoaderData();
  const { workspaceSwitch } = Route.useSearch();
  const params = Route.useParams();
  const navigate = Route.useNavigate();

  // The session window must not open on a foreign id: the route stays unreported until the
  // session belongs to the active workspace.
  if (data.status !== "foreign") {
    return <SessionRouteSync />;
  }

  return (
    <SessionWorkspaceSwitchRouteDecision
      open={workspaceSwitch === "confirm"}
      owner={data.owner}
      onReenter={() => {
        void navigate({
          to: "/agents/$name/sessions/$id",
          params,
          search: {},
          replace: true,
        });
      }}
      onDecline={() => {
        void navigate({ search: { workspaceSwitch: "declined" }, replace: true });
      }}
    />
  );
}
