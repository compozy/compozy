import { useQueryClient } from "@tanstack/react-query";
import { use, type ReactNode } from "react";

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

/** One message, call or card of the transcript: the disclosures inside it are its own. */
export function DisclosureOwner({ id, children }: { id: string; children: ReactNode }) {
  const parent = use(DisclosureOwnerContext);
  return (
    <DisclosureOwnerContext value={parent === null ? null : `${parent}/${id}`}>
      {children}
    </DisclosureOwnerContext>
  );
}
