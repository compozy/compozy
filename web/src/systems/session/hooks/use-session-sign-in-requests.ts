import { toast } from "@compozy/ui";
import { useMutationState, useQueries } from "@tanstack/react-query";
import { useState } from "react";

import {
  browserQueries,
  browserSignInOutcome,
  type BrowserScope,
  type BrowserSignInOutcome,
  type BrowserSignInRequest,
} from "@/systems/browser";
import { useSessionPendingSignIns, type PendingSignIn } from "./use-session-pending-sign-ins";

export interface SessionSignIn {
  tabId: string;
  request: BrowserSignInRequest;
}

function signIn(
  { tabId, ...request }: PendingSignIn,
  outcome: BrowserSignInOutcome,
  completedBy?: BrowserSignInRequest["completedBy"]
) {
  return { tabId, request: { ...request, outcome, completedBy } } satisfies SessionSignIn;
}

/** The request that a mutation of this client answered, or null for another mutation. */
function answeredRequest(variables: unknown): string | null {
  if (typeof variables !== "object" || variables === null) return null;
  if (!("requestId" in variables && "outcome" in variables)) return null;
  return typeof variables.requestId === "string" ? variables.requestId : null;
}

/**
 * The sign-in requests of one session and its subagents. A request that ends elsewhere while it is
 * on screen stays as a notice until the operator dismisses it. A request that the operator
 * declines here leaves at once, and returns if the daemon refuses the answer. An answer on the
 * page beside the session, or in the session panel, needs no notice.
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
  const { pending, resolve } = useSessionPendingSignIns({ scope, sessionId, agentName, enabled });
  const [seen, setSeen] = useState<readonly PendingSignIn[]>([]);
  const [hidden, setHidden] = useState<ReadonlySet<string>>(() => new Set());

  const live = new Map(pending.map(item => [item.id, item]));
  const unseen = pending.filter(item => !seen.some(({ id }) => id === item.id));
  // Adjusting state in render keeps the first paint of a new request and of its notice in step.
  if (unseen.length > 0) setSeen([...seen, ...unseen]);

  // The cache drops an old mutation, so the answer is kept here.
  const answered = useMutationState({
    filters: { status: "success" },
    select: mutation => answeredRequest(mutation.state.variables),
  }).flatMap(id => (id && !hidden.has(id) ? [id] : []));
  if (answered.length > 0) setHidden(new Set([...hidden, ...answered]));

  // The list drops a request when it ends. Only the request itself says how.
  const settled = useQueries({
    queries: seen.map(item => ({
      ...browserQueries.login(scope, item.tabId, item.id),
      enabled: enabled && !live.has(item.id) && !hidden.has(item.id),
      retry: false,
      // An older read can still say that the request waits.
      staleTime: 0,
    })),
  });

  const hide = (id: string) => setHidden(previous => new Set(previous).add(id));
  const show = (id: string) =>
    setHidden(previous => new Set([...previous].filter(item => item !== id)));

  const items = enabled
    ? seen.flatMap((item, index) => {
        if (hidden.has(item.id)) return [];
        const current = live.get(item.id);
        if (current) return [signIn(current, "pending")];
        const last = settled[index]?.data;
        return last && last.status !== "pending"
          ? [signIn(item, browserSignInOutcome(last.status), last.completed_by)]
          : [];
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
