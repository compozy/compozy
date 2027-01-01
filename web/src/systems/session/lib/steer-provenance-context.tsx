import { steerProvenanceForMessages } from "@compozy/client-core/transcript";
import type { ReactNode } from "react";

import { useSessionTranscriptThreadState } from "../hooks/use-session-transcript-thread-messages";
import { SteerProvenanceContext } from "./steer-provenance-context-value";

/** Binds steer markers to message identities over the thread's loaded messages (per thread, per session). */
export function SteerProvenanceProvider({ children }: { children: ReactNode }) {
  const { messages } = useSessionTranscriptThreadState();
  return (
    <SteerProvenanceContext value={steerProvenanceForMessages(messages)}>
      {children}
    </SteerProvenanceContext>
  );
}
