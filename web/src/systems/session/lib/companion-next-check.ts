import type { AgentInstancePayload } from "@/systems/agent/companion-view";

export type CheckClock = Pick<
  AgentInstancePayload,
  "checks_enabled" | "state" | "next_wake" | "next_wake_at"
>;

/** When the next check runs. Undefined while checks are off, paused or already due. */
export function companionNextCheckAt(
  instance: CheckClock | null | undefined,
  now: number
): string | undefined {
  if (!instance?.checks_enabled || instance.state !== "active") return undefined;
  const next = instance.next_wake?.kind === "check" ? instance.next_wake.at : instance.next_wake_at;
  return next && Date.parse(next) > now ? next : undefined;
}
