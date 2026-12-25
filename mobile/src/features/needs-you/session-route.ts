import type { NeedsYouEntry } from "./needs-you-store";
import { sessionTitle } from "./request-entry";

/** The session screen (M5) of a request. */
export function sessionRoute(entry: NeedsYouEntry) {
  const { computerId, session, interaction } = entry.item;
  // The session screen names a session without a title in the language of the app.
  const title = sessionTitle(entry);
  return {
    pathname: "/session",
    params: {
      computer: computerId,
      workspace: session?.workspace_id ?? "",
      session: interaction.session_id,
      ...(title && { title }),
    },
  } as const;
}
