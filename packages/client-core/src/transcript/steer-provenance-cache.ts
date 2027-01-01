import {
  sameSteerProvenanceFacts,
  steerProvenanceFacts,
  steerProvenanceIndex,
  type SteerProvenanceFacts,
  type SteerProvenanceIndex,
  type ThreadMessageLike,
} from "./steer-provenance";
import { createThreadStableValue } from "./thread-stable-value";

// One derivation per loaded message list: the index is a pure function of the
// thread messages, cached by their identity so unrelated renders reuse it and
// nothing is patched into the runtime or the query cache.
const indexByMessages = new WeakMap<object, SteerProvenanceIndex>();
// Every mounted message reads this index, so a delta that touches no marker keeps the same one.
const stableFacts = createThreadStableValue<SteerProvenanceFacts>(sameSteerProvenanceFacts);
const indexByFacts = new WeakMap<SteerProvenanceFacts, SteerProvenanceIndex>();

/** Cached steer provenance index that the transcript and the agent message index share. */
export function steerProvenanceForMessages(
  messages: readonly ThreadMessageLike[]
): SteerProvenanceIndex {
  const cached = indexByMessages.get(messages);
  if (cached) return cached;
  const facts = stableFacts(messages, steerProvenanceFacts(messages));
  const index = indexByFacts.get(facts) ?? steerProvenanceIndex(facts);
  indexByFacts.set(facts, index);
  indexByMessages.set(messages, index);
  return index;
}
