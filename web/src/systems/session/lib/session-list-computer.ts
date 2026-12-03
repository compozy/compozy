import { createContext } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type {
  ComputerIconKind,
  ComputerPlatform,
} from "@/systems/computers/mocks/remote-computers-types";

import { sessionComputerOf, sessionRowKey } from "./session-row-ref";

export interface SessionRowComputerInfo {
  id: string;
  name: string;
  platform: ComputerPlatform;
  iconKind: ComputerIconKind;
  offline: boolean;
  canOperate?: boolean;
}

/**
 * Provides remote-computer provenance (`name`, `platform`, `offline`) to session rows
 * and board cards without threading extra props through every intermediate folder/thread list.
 * Keys use `sessionRowKey({ computerId, sessionId })`. Local rows are absent
 * so they render no computer label (`_uiux.md` U5).
 */
export const SessionWritableComputersContext = createContext<ReadonlySet<ComputerId> | undefined>(
  undefined
);

export const SessionListComputerContext = createContext<
  ReadonlyMap<string, SessionRowComputerInfo> | undefined
>(undefined);

/** Resolves a row's computer label without colliding identical session ids across computers. */
export function lookupSessionComputer(
  map: ReadonlyMap<string, SessionRowComputerInfo> | undefined,
  sessionId: string,
  computerId?: ComputerId
): SessionRowComputerInfo | undefined {
  if (!map) return undefined;
  if (computerId !== undefined) {
    if (!isRemoteComputerId(computerId)) return undefined;
    return map.get(sessionRowKey({ computerId, sessionId }));
  }
  return map.get(sessionId);
}

/**
 * Whether a row's computer can be read now: not offline, and operable by this window. Local rows
 * carry no provenance and always can.
 */
export function sessionComputerReadable(
  map: ReadonlyMap<string, SessionRowComputerInfo> | undefined,
  session: { id: string; computerId?: ComputerId }
): boolean {
  const computer = lookupSessionComputer(map, session.id, sessionComputerOf(session));
  return !computer?.offline && computer?.canOperate !== false;
}
