import {
  parseTimestamp,
  isComputerOffline,
  type MergeSessionComputer,
} from "../sessions/merge-sessions";
import { isPendingInteraction, type PendingInteraction } from "./pending-interactions";

export interface NeedsYouSession {
  readonly id: string;
  readonly workspace_id?: string | null;
  readonly name?: string | null;
  readonly agent_name?: string | null;
  /** Project of the session, when the caller loaded it. */
  readonly workspace_name?: string | null;
  readonly profile_name?: string | null;
}

export interface NeedsYouComputerInput {
  readonly computer: MergeSessionComputer;
  readonly interactions: readonly PendingInteraction[];
  /** Sessions of this computer by ID, to show the session next to each item. */
  readonly sessions?: ReadonlyMap<string, NeedsYouSession>;
}

export interface NeedsYouItem {
  readonly key: string;
  readonly computerId: string;
  readonly computerName: string;
  readonly session: NeedsYouSession | null;
  readonly interaction: PendingInteraction;
}

export interface NeedsYouQueue {
  /** Oldest request first, across every online computer (Business Rule 22). */
  readonly items: readonly NeedsYouItem[];
  /** Offline computers hide their items and show "{computer} is offline." (US-017.EC-2). */
  readonly offlineComputers: readonly { readonly id: string; readonly name: string }[];
  /** The tab badge count (US-017.AC-2). */
  readonly count: number;
}

/** A stable key per computer and request: request IDs are unique only inside one computer. */
export function needsYouItemKey(computerId: string, interaction: PendingInteraction): string {
  return JSON.stringify([computerId, interaction.session_id, interaction.interaction_id]);
}

/**
 * The cross-computer "Needs you" queue (US-017): pending and orphaned interactions of online
 * computers, ordered by request creation time ascending. Ties keep a stable computer and ID order.
 */
export function buildNeedsYouQueue(inputs: readonly NeedsYouComputerInput[]): NeedsYouQueue {
  const items: NeedsYouItem[] = [];
  const offlineComputers: { id: string; name: string }[] = [];
  for (const input of inputs) {
    if (isComputerOffline(input.computer)) {
      offlineComputers.push({ id: input.computer.id, name: input.computer.name });
      continue;
    }
    for (const interaction of input.interactions) {
      if (!isPendingInteraction(interaction)) continue;
      items.push({
        key: needsYouItemKey(input.computer.id, interaction),
        computerId: input.computer.id,
        computerName: input.computer.name,
        session: input.sessions?.get(interaction.session_id) ?? null,
        interaction,
      });
    }
  }
  items.sort((left, right) => {
    const delta =
      parseTimestamp(left.interaction.created_at) - parseTimestamp(right.interaction.created_at);
    if (delta !== 0) return delta;
    return left.key.localeCompare(right.key);
  });
  return { items, offlineComputers, count: items.length };
}
