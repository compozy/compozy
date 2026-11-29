import { createContext } from "react";

import type { SessionPayload } from "../types";

/**
 * Starts "New session with same setup" for a source session: a new, empty session with the
 * source's setup, opened where the host lands its new sessions. Provided by `SessionDeriveHost`.
 * Absent (null) outside a host; entry points hide.
 */
export type SessionSameSetupRequest = (source: SessionPayload) => void;

export const SessionSameSetupContext = createContext<SessionSameSetupRequest | null>(null);
