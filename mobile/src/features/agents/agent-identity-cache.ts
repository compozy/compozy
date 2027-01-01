import { parseAgentAppearance, type AgentAppearance } from "@compozy/client-core/identity";

import type { KeyValueStore } from "@/data/key-value-store";

const KEY_IDENTITIES = "agents.identities.v1";

/** What a screen shows of an agent: the saved face and the name that the user reads. */
export interface AgentIdentity {
  appearance: AgentAppearance | null;
  /** Null when the computer gives the agent no other name than its slug. */
  displayName: string | null;
}

export type Identities = ReadonlyMap<string, AgentIdentity>;

export type IdentityStorage = Pick<KeyValueStore, "getString" | "set">;

const record = (value: unknown): value is Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value);

/**
 * The identities that the phone showed last, by workspace. The list can then name its agents before
 * their computer answers. Unreadable values are the same as no values.
 */
export function savedIdentities(storage: IdentityStorage): Map<string, Identities> {
  const saved = new Map<string, Identities>();
  try {
    const value: unknown = JSON.parse(storage.getString(KEY_IDENTITIES) ?? "null");
    if (!record(value)) return saved;
    for (const [workspace, agents] of Object.entries(value)) {
      if (!record(agents)) continue;
      const known = Object.entries(agents).flatMap(([name, agent]) =>
        record(agent)
          ? [
              [
                name,
                {
                  appearance: parseAgentAppearance(agent.appearance),
                  displayName: typeof agent.displayName === "string" ? agent.displayName : null,
                },
              ] as const,
            ]
          : []
      );
      saved.set(workspace, new Map(known));
    }
  } catch {
    // The next answer of a computer writes the identities again.
  }
  return saved;
}

export function saveIdentities(
  storage: IdentityStorage,
  workspaces: ReadonlyMap<string, Identities>
): void {
  const value = Object.fromEntries(
    [...workspaces].map(([workspace, agents]) => [workspace, Object.fromEntries(agents)])
  );
  storage.set(KEY_IDENTITIES, JSON.stringify(value));
}
