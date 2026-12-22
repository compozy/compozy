import { QUESTION_INTERACTION_KIND, resolveSessionTitle } from "@compozy/client-core";

import type { NeedsYouEntry } from "./needs-you-store";

/** The title of the session. Null while it has none. */
export function sessionTitle({ item: { session } }: NeedsYouEntry): string | null {
  return session && resolveSessionTitle(session);
}

export function isQuestion({ item }: NeedsYouEntry): boolean {
  return item.interaction.kind === QUESTION_INTERACTION_KIND;
}
