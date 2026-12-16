import { createContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";

/** The session a transcript surface belongs to; actions post back to its owner. */
export interface SessionSurfaceScope {
  sessionId: string;
  workspaceId: string;
  computerId: ComputerId;
}

export const SurfaceScopeContext = createContext<SessionSurfaceScope | null>(null);
