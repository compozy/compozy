import { toast } from "@compozy/ui";
import { useQueries } from "@tanstack/react-query";
import { useState } from "react";

import {
  browserQueries,
  browserSignInOutcome,
  useBrowserLoginRequests,
  useBrowserTabs,
  type BrowserLoginRequest,
  type BrowserScope,
  type BrowserSignInRequest,
} from "@/systems/browser";

export interface SessionSignIn {
  tabId: string;
  request: BrowserSignInRequest;
}

function signIn(request: BrowserLoginRequest, agentName: string): SessionSignIn {
  return {
    tabId: request.tab_id,
    request: {
      id: request.request_id,
      sessionId: request.session_id,
      agentName,
      url: request.url,
      reason: request.reason,
      expiresAt: request.deadline_at,
      outcome: browserSignInOutcome(request.status),
    },
  };
}

/**
 * The sign-in requests of one session. A request that ends elsewhere while it is on screen stays
 * as a notice until the operator dismisses it. A request that the operator declines here leaves
 * at once, and returns if the daemon refuses the answer.
 */
export function useSessionSignInRequests({
  scope,
  sessionId,
  agentName,
  enabled,
}: {
  scope: BrowserScope;
  sessionId: string;
  agentName: string;
  enabled: boolean;
}) {
  const { tabs } = useBrowserTabs(scope, enabled);
  const { requests, resolve } = useBrowserLoginRequests(scope, enabled ? tabs : []);
  const [seen, setSeen] = useState<readonly BrowserLoginRequest[]>([]);
  const [hidden, setHidden] = useState<ReadonlySet<string>>(() => new Set());

  const live = new Map(
    requests.flatMap(request =>
      request.session_id === sessionId ? [[request.request_id, request] as const] : []
    )
  );
  const unseen = [...live.values()].filter(
    request =>
      request.status === "pending" && !seen.some(item => item.request_id === request.request_id)
  );
  // Adjusting state in render keeps the first paint of a new request and of its notice in step.
  if (unseen.length > 0) setSeen([...seen, ...unseen]);

  // A tab drops its request when the request ends. Only the request itself says how.
  const settled = useQueries({
    queries: seen.map(request => ({
      ...browserQueries.login(scope, request.tab_id, request.request_id),
      enabled: enabled && !live.has(request.request_id) && !hidden.has(request.request_id),
      retry: false,
    })),
  });

  const hide = (id: string) => setHidden(previous => new Set(previous).add(id));
  const show = (id: string) =>
    setHidden(previous => new Set([...previous].filter(item => item !== id)));

  const items = enabled
    ? seen.flatMap((request, index) => {
        if (hidden.has(request.request_id)) return [];
        const current = live.get(request.request_id);
        if (current) return [signIn(current, agentName)];
        const last = settled[index]?.data;
        return last && last.status !== "pending" ? [signIn(last, agentName)] : [];
      })
    : [];

  return {
    items,
    decline: ({ tabId, request }: SessionSignIn) => {
      hide(request.id);
      resolve.mutate(
        { tabId, requestId: request.id, outcome: "canceled" },
        {
          onError: error => {
            show(request.id);
            toast.error(error.message);
          },
        }
      );
    },
    dismiss: ({ request }: SessionSignIn) => hide(request.id),
  };
}
