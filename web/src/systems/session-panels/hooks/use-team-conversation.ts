import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import type { TeamConversation } from "../lib/team-run/types";
import {
  teamConversationLogic,
  type TeamConversationStore,
} from "../stores/team-conversation-store";
import { usePanelBlockHost } from "./use-panel-block-host";

export interface UseTeamConversationInput {
  conversation: TeamConversation;
  /** The content is from the current revision. Before that, the program has no messages to filter. */
  ready: boolean;
  /** The request of another surface. Its key changes for each request. */
  focus?: { key: number; message?: number };
}

/** The view state of an open Conversation tab, connected to the program. */
export function useTeamConversation({
  conversation,
  ready,
  focus,
}: UseTeamConversationInput): TeamConversationStore {
  const { sendEvent } = usePanelBlockHost();
  const store = useStore(teamConversationLogic, undefined);
  const { feedId } = conversation;

  const send = useEffectEvent((handler: string, payload: Record<string, unknown>) => {
    sendEvent?.(handler, [{ block: feedId, ...payload }]);
  });
  useEffect(() => {
    const subscription = store.on("sent", ({ handler, payload }) => send(handler, payload));
    return () => subscription.unsubscribe();
  }, [store]);

  // The program drops its filter when the tab loads again, for example after a new connection.
  useEffect(() => {
    if (ready) store.trigger.filterLost();
  }, [store, ready]);

  useEffect(() => {
    const number = focus?.message;
    if (number === undefined) return;
    store.trigger.jumped({ number });
    store.trigger.messageOpened({ number });
  }, [store, focus]);

  return store;
}

/** The part of the view state that most views read. */
export function useConversationState(store: TeamConversationStore) {
  return useSelector(store, snapshot => snapshot.context);
}
