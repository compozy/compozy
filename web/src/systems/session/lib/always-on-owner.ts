import { queryOptions, type QueryClient } from "@tanstack/react-query";

import { computerQueryKey, type ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";
import type { ProfileScopeParams } from "@/systems/profiles";

import type { SessionLineagePayload } from "../types";
import { sessionKeys } from "./query-keys";
import { SESSION_DETAIL_STALE_TIME_MS, sessionScopedDetailOptions } from "./query-options";

type OwnerLineage = Pick<SessionLineagePayload, "kind" | "parent_session_id"> | null | undefined;

/**
 * The always-on agent whose thread holds a session: its main session, or a side chat, child, or
 * subagent under it. It walks the parent chain as the catalog's `instance_threads` filter does: a
 * fork is a new top-level session and ends the walk, and so does a continuation of a main, while a
 * continuation of another thread member stays in the thread. The root is never a shortcut: a
 * fork's descendants keep the main as their lineage root (#2471 BUG-2). `readLineage` loads an
 * ancestor's lineage; a cycle or a missing ancestor ends outside every thread. It is the fallback
 * for a daemon that predates `instance_thread_main_session_id`: past a deleted continuation an
 * ancestor has no detail to read, so only the daemon's membership places such a session.
 */
export async function alwaysOnThreadOwner(
  instances: readonly AgentInstancePayload[],
  session: { id: string; lineage?: OwnerLineage },
  readLineage: (sessionId: string) => Promise<OwnerLineage>
): Promise<AgentInstancePayload | undefined> {
  const byMain = new Map(instances.map(instance => [instance.main_session_id, instance]));
  const own = byMain.get(session.id);
  if (own) return own;
  const seen = new Set([session.id]);
  let lineage = session.lineage;
  for (;;) {
    const parent = lineage?.parent_session_id?.trim();
    if (!parent || lineage?.kind === "fork" || seen.has(parent)) return undefined;
    const main = byMain.get(parent);
    if (main) return lineage?.kind === "continue" ? undefined : main;
    seen.add(parent);
    lineage = await readLineage(parent);
  }
}

const OWNER_KEY = "always-on-thread-owner";

/**
 * Rereads a computer's owner lookups after a lineage change (a reparent or detach): an ancestor's
 * move changes the owner without changing the open session's own key. The daemon-named owner
 * rides on each session's detail read, so those reread too.
 */
export function invalidateAlwaysOnThreadOwners(client: QueryClient, computerId?: ComputerId) {
  return Promise.all([
    client.invalidateQueries({ queryKey: computerQueryKey(computerId, OWNER_KEY) }),
    client.invalidateQueries({ queryKey: sessionKeys.forComputer(computerId).byIdAll() }),
  ]);
}

/**
 * The id of the always-on agent whose thread holds the open session, or `null`: ancestors load
 * through their cached scoped detail reads (US-004 AC-4).
 */
export function alwaysOnThreadOwnerOptions(input: {
  instances: readonly AgentInstancePayload[];
  session: { id: string; lineage?: OwnerLineage };
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  enabled: boolean;
}) {
  const { instances, session, lens, computerId } = input;
  const detail = (id: string) =>
    sessionScopedDetailOptions(id, lens, { computerId, liveTail: false });
  const mains = instances.map(instance => `${instance.id}:${instance.main_session_id}`).sort();
  const lineage = session.lineage;
  return queryOptions({
    queryKey: computerQueryKey(
      computerId,
      OWNER_KEY,
      ...detail(session.id).queryKey,
      lineage?.kind ?? "",
      lineage?.parent_session_id ?? "",
      mains
    ),
    queryFn: async ({ client }) => {
      const owner = await alwaysOnThreadOwner(instances, session, async id => {
        const ancestor = await client.fetchQuery(detail(id)).catch(() => null);
        return ancestor?.lineage;
      });
      return owner?.id ?? null;
    },
    staleTime: SESSION_DETAIL_STALE_TIME_MS,
    retry: false,
    enabled: input.enabled,
  });
}
