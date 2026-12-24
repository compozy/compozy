import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_conversation";

import type { ConversationKind } from "../../../lib/team-run/conversation";

const PLURAL: Record<ConversationKind, typeof m.swarm_conversation_questions> = {
  question: m.swarm_conversation_questions,
  decision: m.swarm_conversation_decisions,
  handoff: m.swarm_conversation_handoffs,
  problem: m.swarm_conversation_problems,
  result: m.swarm_conversation_results,
  note: m.swarm_conversation_only_notes,
};

/** The name of a kind as a filter. The icon and the color come from `TalkKindIcon`. */
export function kindPlural(kind: ConversationKind, locale: Locale): string {
  return PLURAL[kind]({}, { locale });
}
