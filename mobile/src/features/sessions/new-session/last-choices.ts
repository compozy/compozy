import type { KeyValueStore } from "@/data/key-value-store";

interface ComputerChoices {
  projectId: string;
  /** The last agent of each project. Two projects can have different agents. */
  agents: Record<string, string>;
}

interface SavedChoices {
  computerId: string;
  byComputer: Record<string, ComputerChoices>;
}

const KEY = "new-session.last-choices";

function read(store: Pick<KeyValueStore, "getString">): SavedChoices | null {
  try {
    const saved: unknown = JSON.parse(store.getString(KEY) ?? "null");
    return saved !== null && typeof saved === "object" && "byComputer" in saved
      ? (saved as SavedChoices)
      : null;
  } catch {
    // Unreadable choices are the same as no choices. The next start replaces them.
    return null;
  }
}

/** The choices of the last session that this phone started. They are the defaults of the next one. */
export function createLastChoices(store: Pick<KeyValueStore, "getString" | "set">) {
  const forComputer = (id: string) => read(store)?.byComputer?.[id];
  return {
    computerId: (): string | null => read(store)?.computerId ?? null,
    projectId: (computerId: string): string | null => forComputer(computerId)?.projectId ?? null,
    agentName: (computerId: string, projectId: string): string | null =>
      forComputer(computerId)?.agents?.[projectId] ?? null,
    save(computerId: string, { projectId, agentName }: { projectId: string; agentName: string }) {
      const agents = { ...forComputer(computerId)?.agents, [projectId]: agentName };
      const byComputer = { ...read(store)?.byComputer, [computerId]: { projectId, agents } };
      store.set(KEY, JSON.stringify({ computerId, byComputer }));
    },
  };
}
