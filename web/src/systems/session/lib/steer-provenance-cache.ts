import { type Locale } from "@compozy/i18n";

import {
  sameSteerProvenanceFacts,
  steerProvenanceFacts,
  steerProvenanceIndex,
  type SteerProvenanceFacts,
  type SteerProvenanceIndex,
  type ThreadMessageLike,
} from "./steer-provenance";
import { createThreadStableValue } from "./thread-stable-value";

interface CachedSteerProvenance {
  locale: Locale;
  index: SteerProvenanceIndex;
}

// One derivation per loaded message list: the index is a pure function of the
// thread messages, cached by their identity so unrelated renders reuse it and
// nothing is patched into the runtime or the query cache.
const indexByMessages = new WeakMap<object, CachedSteerProvenance>();
// Every mounted message reads this index, so a delta that touches no marker keeps the same one.
const stableFacts = createThreadStableValue<SteerProvenanceFacts>(sameSteerProvenanceFacts);
const indexByFacts = new WeakMap<SteerProvenanceFacts, SteerProvenanceIndex>();

/** Cached steer provenance index shared by `SteerProvenanceProvider` and `useAgentMessageIndex`. */
export function steerProvenanceForMessages(
  messages: readonly ThreadMessageLike[],
  locale: Locale
): SteerProvenanceIndex {
  const cached = indexByMessages.get(messages);
  if (cached && cached.locale === locale) return cached.index;
  const facts = stableFacts(messages, steerProvenanceFacts(messages, locale));
  const index = indexByFacts.get(facts) ?? steerProvenanceIndex(facts);
  indexByFacts.set(facts, index);
  indexByMessages.set(messages, { locale, index });
  return index;
}
