import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { useSessionTranscriptThreadState } from "../hooks/use-session-transcript-thread-messages";
import { steerProvenanceForMessages } from "./steer-provenance-cache";
import { SteerProvenanceContext } from "./steer-provenance-context-value";

/** Binds steer markers to message identities over the thread's loaded messages (per thread, per session). */
export function SteerProvenanceProvider({ children }: { children: ReactNode }) {
  const locale = useLocale();

  const { messages } = useSessionTranscriptThreadState();
  return (
    <SteerProvenanceContext value={steerProvenanceForMessages(messages, locale)}>
      {children}
    </SteerProvenanceContext>
  );
}
