import { createContext } from "react";

import type { TranscriptDisclosures } from "../lib/transcript-disclosures";

/** The remembered choices of the transcript around this subtree; `null` outside a transcript. */
export const TranscriptDisclosuresContext = createContext<TranscriptDisclosures | null>(null);

/**
 * The path of the message, the call or the card that holds the disclosures of this subtree. The
 * names below it are unique only inside it. `null` outside a transcript: a choice is local there.
 */
export const DisclosureOwnerContext = createContext<string | null>(null);
