import { createContext } from "react";

/** The session a transcript surface belongs to; actions post back to it. */
export interface SessionSurfaceScope {
  sessionId: string;
  workspaceId: string;
}

export const SurfaceScopeContext = createContext<SessionSurfaceScope | null>(null);
