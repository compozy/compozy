import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent, useRef } from "react";

import type { TeamConversation } from "../lib/team-run/conversation-types";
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

  // After a new connection the program starts without the filter of this tab. The first content of
  // the tab is not such a case, and neither is a return from the member view.
  const connected = useRef({ once: false, lost: false });
  useEffect(() => {
    const state = connected.current;
    if (!ready) {
      state.lost = state.once;
      return;
    }
    state.once = true;
    if (!state.lost) return;
    state.lost = false;
    store.trigger.filterLost();
  }, [store, ready]);

  // A request runs one time, also when the tab shows again after the member view.
  const handled = useRef(0);
  useEffect(() => {
    if (!focus || focus.key === handled.current) return;
    handled.current = focus.key;
    if (focus.message !== undefined) store.trigger.messageRequested({ number: focus.message });
  }, [store, focus]);

  return store;
}

/** The part of the view state that most views read. */
export function useConversationState(store: TeamConversationStore) {
  return useSelector(store, snapshot => snapshot.context);
}
