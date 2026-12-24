/** The checks before the operator can bring an archived lead back. */
import type { SessionPayload } from "@/systems/session/types";

const SWARM_NAMESPACE = "swarm";

/**
 * True for the archived lead of this swarm only. The caller already knows that the session is in the
 * scope of the panel.
 */
export function isArchivedLead(
  session: Pick<SessionPayload, "archived_at" | "annotation">,
  swarmId: string
): boolean {
  const { annotation } = session;
  return Boolean(
    session.archived_at &&
    annotation?.namespace === SWARM_NAMESPACE &&
    annotation.kind === "lead" &&
    annotation.key === swarmId
  );
}
