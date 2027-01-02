import { createContext } from "react";

import type { ReasoningEffort, RuntimeSpeed } from "@/lib/api-contract";
import type { RuntimeACPOptionSelection } from "@/systems/runtime";
import type { SessionPromptRuntimeStore } from "../stores/session-prompt-runtime-store";
import type { SessionPayload } from "../types";

/** Runtime intent captured when a user dispatches one session prompt. */
export interface SessionPromptRuntimeSnapshot {
  provider: string;
  model?: string;
  reasoning_effort?: ReasoningEffort;
  speed?: RuntimeSpeed;
  acp_options?: RuntimeACPOptionSelection[];
}

export const SessionPromptRuntimeContext = createContext<SessionPromptRuntimeStore | null>(null);
/** The loaded session owns its runtime, its reserve model, and the scope used for its requests. */
export const SessionPromptRuntimeSessionContext = createContext<
  Pick<SessionPayload, "limit_fallback" | "profile_name" | "runtime" | "workspace_id"> | undefined
>(undefined);

/** The live session badge, so runtime notes follow the turn without a reread. */
export const SessionPromptRuntimeActivityContext = createContext<
  SessionPayload["badge"] | undefined
>(undefined);

/** Draft hosts persist locally until a session exists. */
export const SessionPromptRuntimePersistenceContext = createContext<
  ((runtime: SessionPromptRuntimeSnapshot) => void) | null
>(null);
