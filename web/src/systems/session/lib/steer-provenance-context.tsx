import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { useSessionTranscriptThreadState } from "../hooks/use-session-transcript-thread-messages";
import {
  sameSteerProvenanceFacts,
  steerProvenanceFacts,
  steerProvenanceIndex,
  type SteerProvenanceFacts,
  type SteerProvenanceIndex,
} from "./steer-provenance";
import { SteerProvenanceContext } from "./steer-provenance-context-value";
import { createThreadStableValue } from "./thread-stable-value";

// One derivation per loaded message list: the index is a pure function of the
// thread messages, cached by their identity so unrelated renders reuse it and
// nothing is patched into the runtime or the query cache.
const indexByMessages = new WeakMap<object, SteerProvenanceIndex>();
// Every mounted message reads this index, so a delta that touches no marker keeps the same one.
const stableFacts = createThreadStableValue<SteerProvenanceFacts>(sameSteerProvenanceFacts);
const indexByFacts = new WeakMap<SteerProvenanceFacts, SteerProvenanceIndex>();

function indexFor(messages: readonly object[], locale: Locale): SteerProvenanceIndex {
  const cached = indexByMessages.get(messages);
  if (cached) return cached;
  const facts = stableFacts(messages, steerProvenanceFacts(messages, locale));
  const index = indexByFacts.get(facts) ?? steerProvenanceIndex(facts);
  indexByFacts.set(facts, index);
  indexByMessages.set(messages, index);
  return index;
}

/** Binds steer markers to message identities over the thread's loaded messages (per thread, per session). */
export function SteerProvenanceProvider({ children }: { children: ReactNode }) {
  const locale = useLocale();

  const { messages } = useSessionTranscriptThreadState();
  return (
    <SteerProvenanceContext value={indexFor(messages, locale)}>{children}</SteerProvenanceContext>
  );
}
