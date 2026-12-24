import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { createFileRoute, redirect } from "@tanstack/react-router";
import { useEffect } from "react";
import { toast } from "@compozy/ui";

import type { SessionPermalinkRouteContext } from "./-session-permalink-route";
import { SessionWorkspaceSwitchRouteDecision } from "./-session-workspace-switch";
import { consumeSessionFindSearch, validateSessionDeepLinkSearch } from "@/systems/session";

/**
 * Permalink-by-id redirect. Resolves the agent name for a session and
 * forwards to the canonical `/agents/$name/sessions/$id` route. Used by
 * external surfaces (automation history, task tree) that hold a session id
 * without the originating agent in scope. A session owned by another workspace
 * offers the routed switch confirmation; every other resolution failure keeps
 * the desktop up and surfaces as a toast.
 */
export const Route = createFileRoute("/_app/session/$id")({
  validateSearch: validateSessionDeepLinkSearch,
  beforeLoad: async options => {
    const { params, preload, search } = options;
    const rest = preload
      ? null
      : consumeSessionFindSearch(search, { computerId: search.computer, sessionId: params.id });
    if (rest !== null) throw redirect({ to: "/session/$id", params, search: rest, replace: true });
    return (await import("./-session-permalink-route")).redirectSessionPermalinkRoute(options);
  },
  component: SessionPermalinkFallback,
});

function SessionPermalinkFallback() {
  const locale = useLocale();

  const routeContext = Route.useRouteContext() as SessionPermalinkRouteContext;
  const { workspaceSwitch } = Route.useSearch();
  const params = Route.useParams();
  const navigate = Route.useNavigate();
  const owner = routeContext.sessionOwner;
  const message = owner
    ? null
    : (routeContext.permalinkError ?? m.web_routes_session_not_found({}, { locale }));
  useEffect(() => {
    if (message) toast.error(message);
  }, [message]);

  if (!owner) return null;

  return (
    <SessionWorkspaceSwitchRouteDecision
      open={workspaceSwitch === "confirm"}
      owner={owner}
      onReenter={() => {
        void navigate({ to: "/session/$id", params, search: {}, replace: true });
      }}
      onDecline={() => {
        void navigate({ search: { workspaceSwitch: "declined" }, replace: true });
      }}
    />
  );
}
