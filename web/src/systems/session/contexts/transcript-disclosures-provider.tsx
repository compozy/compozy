import { useQueryClient } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { transcriptDisclosures } from "../lib/transcript-disclosures";
import {
  DisclosureOwnerContext,
  TranscriptDisclosuresContext,
} from "./transcript-disclosures-context-value";

/** Remembers what the reader opens in a session's transcript, also after a session switch. */
export function TranscriptDisclosuresProvider({
  sessionId,
  children,
}: {
  sessionId: string;
  children: ReactNode;
}) {
  const queryClient = useQueryClient();
  return (
    <TranscriptDisclosuresContext value={transcriptDisclosures(queryClient, sessionId)}>
      <DisclosureOwnerContext value="transcript">{children}</DisclosureOwnerContext>
    </TranscriptDisclosuresContext>
  );
}
