import { derivePendingPermissions, type PermissionRequest } from "@compozy/client-core";

import { contextPercent } from "./composer/context-usage";
import type { SessionSnapshot } from "./session-snapshot";
import { shareEqual } from "./share-equal";

/** An open session without its entries: what the screen around the transcript needs. */
export interface OpenSessionView extends Omit<SessionSnapshot, "entries"> {
  /** The undecided permission requests of the loaded transcript. */
  permissions: PermissionRequest[];
  /** How full the agent's context is. Null without a report. */
  contextPercent: number | null;
}

function openSessionView({ entries, ...rest }: SessionSnapshot): OpenSessionView {
  return {
    ...rest,
    permissions: derivePendingPermissions(
      entries.map(({ message }) => ({ content: message.parts }))
    ),
    contextPercent: contextPercent(entries),
  };
}

/**
 * Reads the view of a store. The result stays the same object until a value in it changes, so new
 * text of the agent does not render the header and the composer.
 */
export function openSessionViewReader(getSnapshot: () => SessionSnapshot): () => OpenSessionView {
  let snapshot = getSnapshot();
  let view = openSessionView(snapshot);
  return () => {
    const next = getSnapshot();
    if (next !== snapshot) {
      snapshot = next;
      view = shareEqual(view, openSessionView(next));
    }
    return view;
  };
}
