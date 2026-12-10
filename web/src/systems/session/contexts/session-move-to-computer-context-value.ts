import { createContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";

/**
 * Opens "Continue on another computer" for a session, from its row menu, card or the palette.
 * Absent (null) outside a host and in a browser on a hosted route: the menu then hides the verb.
 */
export type SessionMoveToComputerRequest = (source: SessionPayload) => void;

export const SessionMoveToComputerContext = createContext<SessionMoveToComputerRequest | null>(
  null
);

/** A move a surface started and the window host follows until it lands (`_uiux.md` S8). */
export interface SessionMoveFollowRequest {
  moveId: string;
  source: SessionPayload;
  sourceComputer: ComputerId;
}

/**
 * Hands a started move to the window host. The agent's card unmounts when its request settles or
 * the copy seals, before the move lands, so the host retargets the window instead.
 */
export const SessionMoveFollowContext = createContext<
  ((request: SessionMoveFollowRequest) => void) | null
>(null);
