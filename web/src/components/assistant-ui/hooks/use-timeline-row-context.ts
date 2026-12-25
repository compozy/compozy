import { createContext, use, useState } from "react";
import { createStoreLogic } from "@xstate/store";

import { TranscriptDisclosuresContext } from "@/systems/session/contexts/transcript-disclosures-context-value";
import {
  type MessageExpansion,
  rememberMessageExpansion,
  type TranscriptDisclosures,
} from "@/systems/session/lib/transcript-disclosures";
import type { SessionWorkGroupAnchor } from "../session-timeline.logic";

export type TimelineExpansion = "work-group" | "turn" | "changed-files";

function toggled(ids: ReadonlySet<string>, id: string): Set<string> {
  const next = new Set(ids);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  return next;
}

export const timelineRowLogic = createStoreLogic({
  context: (remembered: MessageExpansion | undefined): MessageExpansion =>
    remembered ?? {
      expandedWorkGroups: new Set(),
      workGroupAnchors: new Map(),
      expandedTurns: new Set(),
      expandedChangedFiles: new Set(),
    },
  on: {
    workGroupExpansionToggled: (context, event: { id: string }) => ({
      ...context,
      expandedWorkGroups: toggled(context.expandedWorkGroups, event.id),
    }),
    workGroupAnchorObserved: (context, event: SessionWorkGroupAnchor) => {
      const previous = context.workGroupAnchors.get(event.groupId);
      const sameAnchor =
        previous !== undefined &&
        previous.turnId === event.turnId &&
        previous.anchorEntryId === event.anchorEntryId;
      if (sameAnchor) return context;
      const workGroupAnchors = new Map(context.workGroupAnchors);
      workGroupAnchors.set(event.groupId, event);
      return { ...context, workGroupAnchors };
    },
    turnExpansionToggled: (context, event: { id: string }) => ({
      ...context,
      expandedTurns: toggled(context.expandedTurns, event.id),
    }),
    changedFilesExpansionToggled: (context, event: { id: string }) => ({
      ...context,
      expandedChangedFiles: toggled(context.expandedChangedFiles, event.id),
    }),
  },
});

export type TimelineRowStore = ReturnType<typeof timelineRowLogic.createStore>;

// Context provides only the stable, per-message store handle. Each row selects
// its own primitive expansion state so other rows ignore unrelated transitions.
export const TimelineRowContext = createContext<TimelineRowStore | null>(null);

function openTimelineRowStore(
  disclosures: TranscriptDisclosures | null,
  messageId: string | undefined
): TimelineRowStore {
  if (disclosures === null || messageId === undefined) {
    return timelineRowLogic.createStore(undefined);
  }
  const store = timelineRowLogic.createStore(disclosures.messages.get(messageId));
  store.subscribe(({ context }) => rememberMessageExpansion(disclosures, messageId, context));
  return store;
}

/**
 * What is open in one message. The message unmounts when it leaves the virtual window: the
 * transcript remembers the groups the reader opened, and the next mount starts with them.
 */
export function useTimelineRowStore(messageId: string | undefined): TimelineRowStore {
  const disclosures = use(TranscriptDisclosuresContext);
  const [store] = useState(() => openTimelineRowStore(disclosures, messageId));
  return store;
}

export function useTimelineRowContext(): TimelineRowStore {
  const context = use(TimelineRowContext);
  if (!context) {
    throw new Error("Timeline row views must render within a TimelineRowContext provider");
  }
  return context;
}

export function toggleTimelineExpansion(
  store: TimelineRowStore,
  expansion: TimelineExpansion,
  id: string
): void {
  switch (expansion) {
    case "work-group":
      store.trigger.workGroupExpansionToggled({ id });
      break;
    case "turn":
      store.trigger.turnExpansionToggled({ id });
      break;
    case "changed-files":
      store.trigger.changedFilesExpansionToggled({ id });
      break;
  }
}
