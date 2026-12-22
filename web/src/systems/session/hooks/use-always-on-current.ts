import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";
import { useProfileReadScope } from "@/systems/profiles";

import { alwaysOnThreadOwnerOptions } from "../lib/always-on-owner";
import { parseSessionRowKey } from "../lib/session-row-ref";
import { useSessionLineage } from "./use-sessions";

/**
 * Which of these agents the open session belongs to: its main session, or a side chat, child, or
 * subagent in its thread, found by walking the open session's parent chain. A main session needs no
 * read; a `null` session or an empty instance list reads nothing.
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
  const walked = reads && session?.id === id;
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
  if (!walked) return undefined;
  return owner.data ?? undefined;
}
