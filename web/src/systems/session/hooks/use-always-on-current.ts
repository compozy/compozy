import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";
import { useProfileReadScope } from "@/systems/profiles";

import { alwaysOnThreadOwnerOptions } from "../lib/always-on-owner";
import { parseSessionRowKey } from "../lib/session-row-ref";
import { useSessionLineage } from "./use-sessions";

/**
 * Which of these agents the open session belongs to: its main session, or a side chat, child, or
 * subagent in its thread. The daemon names the thread's main on the session detail read; a daemon
 * that predates `instance_thread_main_session_id` leaves the client to walk the parent chain. A
 * main session needs no read; a `null` session or an empty instance list reads nothing.
 */
export function useAlwaysOnCurrentId(
  instances: readonly AgentInstancePayload[],
  currentSessionId: string | null | undefined,
  computerId?: ComputerId
): string | undefined {
  const { params } = useProfileReadScope();
  const current = parseSessionRowKey(currentSessionId?.trim() ?? "");
  const id = current.computerId === normalizeComputerId(computerId) ? current.sessionId : "";
  const main = instances.find(instance => id !== "" && instance.main_session_id === id);
  // No agents means nothing to match: the lineage read waits for at least one instance.
  const reads = id !== "" && instances.length > 0 && main === undefined;
  const session = useSessionLineage(id, reads, computerId);
  const loaded = reads && session?.id === id;
  const named = loaded ? session.instance_thread_main_session_id : undefined;
  const walked = loaded && named == null;
  const owner = useQuery(
    alwaysOnThreadOwnerOptions({
      instances,
      session: session ?? { id },
      lens: isRemoteComputerId(computerId) ? { all_profiles: true } : params,
      computerId,
      enabled: walked,
    })
  );
  if (main) return main.id;
  if (!loaded) return undefined;
  if (named != null) {
    return named === "" ? undefined : instances.find(i => i.main_session_id === named)?.id;
  }
  return owner.data ?? undefined;
}
