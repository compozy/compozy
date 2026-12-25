import type { AgentInstancePayload } from "@/systems/agent";

import type { SessionPayload } from "../types";

/**
 * The current session after an agent switch or an always-on instance rotation.
 */
export function sessionSuccessorId(
  session: SessionPayload & { instance_id?: string },
  instances: readonly Pick<AgentInstancePayload, "id" | "main_session_id">[]
): string | null {
  if (session.replaced_by_session_id) return session.replaced_by_session_id;
  if (!session.instance_id) return null;
  const main = instances.find(instance => instance.id === session.instance_id)?.main_session_id;
  return main && main !== session.id ? main : null;
}
