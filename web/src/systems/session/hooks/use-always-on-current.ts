import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";

import { alwaysOnOwnerOf } from "../lib/always-on-owner";
import { parseSessionRowKey } from "../lib/session-row-ref";
import { useSessionLineage } from "./use-sessions";

/**
 * Which of these agents the open session belongs to: its main session, or a side chat, child, or
 * subagent under it, read from the open session's lineage. A main session needs no read; a `null`
 * session or an empty instance list reads nothing.
 */
export function useAlwaysOnCurrentId(
  instances: readonly AgentInstancePayload[],
  currentSessionId: string | null | undefined,
  computerId?: ComputerId
): string | undefined {
  const current = parseSessionRowKey(currentSessionId?.trim() ?? "");
  const id = current.computerId === normalizeComputerId(computerId) ? current.sessionId : "";
  const main = instances.find(instance => id !== "" && instance.main_session_id === id);
  // No agents means nothing to match: the lineage read waits for at least one instance.
  const session = useSessionLineage(
    id,
    id !== "" && instances.length > 0 && main === undefined,
    computerId
  );
  if (main) return main.id;
  if (id === "" || session?.id !== id) return undefined;
  return alwaysOnOwnerOf(instances, session)?.id;
}
