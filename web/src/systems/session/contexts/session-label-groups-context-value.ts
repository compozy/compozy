import { createContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionLabelGroupPayload } from "../lib/session-labels-types";

export type SessionLabelGroupsLookup = (
  computerId: ComputerId,
  profileId: string
) => readonly SessionLabelGroupPayload[];

export const SessionLabelGroupsContext = createContext<SessionLabelGroupsLookup | null>(null);
