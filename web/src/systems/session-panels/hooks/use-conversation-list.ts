import { useVirtualList, type VirtualListController } from "@compozy/ui";
import { useEffect, useEffectEvent, useState, type RefObject } from "react";

import {
  isNarrowed,
  keyOfMessage,
  type ConversationFilter,
  type ConversationRow,
} from "../lib/team-run/conversation";
import type { TeamConversation } from "../lib/team-run/conversation-types";
import type { ConversationState, TeamConversationStore } from "../stores/team-conversation-store";
import { useElementShown } from "./use-element-shown";

/** Height of a row before the browser measures it. */
function estimateRow(row: ConversationRow): number {
  if (row.type !== "message") return 44;
  const { message, above } = row;
  if (message.kind === "system") return 44;
  let height = 128;
  if (message.replyTo !== undefined && message.replyTo !== above) height += 56;
  if (message.images.length > 0) height += 104;
  if (message.body.truncated || message.body.text.length > 700) height += 40;
  return height;
}

function keyOf(row: ConversationRow): string {
  return row.key;
}

function isCovered(element: HTMLElement | null): boolean {
  return element !== null && getComputedStyle(element).visibility === "hidden";
}

export interface UseConversationListInput {
  store: TeamConversationStore;
  conversation: TeamConversation;
  rows: readonly ConversationRow[];
  filter: ConversationFilter;
  target: ConversationState["target"];
  /** The open message. It covers the list of a narrow panel. */
  opened: number | null;
  /** The content is from the current revision. */
  ready: boolean;
  /** The element of the list. Its place on the screen tells whether the operator sees it. */
  rootRef: RefObject<HTMLElement | null>;
}

export interface UseConversationListResult {
  list: VirtualListController<ConversationRow>;
  /** New messages below the screen. `null` while the list shows its newest message. */
  newBelow: number | null;
  goToNewest: () => void;
  /** The list shows this row again after another view covered it. */
  holdPlace: (key: string) => void;
}

/** The position of the chat: where it opens, its jumps, and what the operator saw. */
export function useConversationList({
  store,
  conversation,
  rows,
  filter,
  target,
  opened,
  ready,
  rootRef,
}: UseConversationListInput): UseConversationListResult {
  // The virtual list keeps mutable measurements that a compiled reader would hold.
  "use no memo";

  const shown = useElementShown(rootRef);
  // A list that shows again starts at its first place. That is the held row, or the newest message.
  const [place, setPlace] = useState<string | null>(() => {
    const key = target ? keyOfMessage(target.number) : null;
    return key !== null && rows.some((row, index) => row.key === key && index < rows.length - 1)
      ? key
      : null;
  });
  const list = useVirtualList({
    items: rows,
    getKey: keyOf,
    estimateSize: estimateRow,
    initialScroll: place === null ? "end" : { key: place, align: "center" },
  });
  const { newer = false, unreadFrom, last } = conversation;

  const showTarget = useEffectEvent((number: number, asked: boolean) => {
    if (list.scrollToKey(keyOfMessage(number), "center")) store.trigger.targetReached();
    else if (!asked) store.trigger.targetMissing();
  });
  useEffect(() => {
    if (target && ready) showTarget(target.number, target.asked);
  }, [target, ready, rows]);

  const goToEnd = useEffectEvent(() => list.scrollToEnd());
  useEffect(() => {
    const subscription = store.on("followed", () => goToEnd());
    return () => subscription.unsubscribe();
  }, [store]);

  // Only a list that can hide nothing proves that the operator saw the messages.
  const saw =
    shown && ready && list.isAtEnd && !newer && !isNarrowed(filter) && unreadFrom !== undefined;
  useEffect(() => {
    if (saw && !isCovered(rootRef.current)) store.trigger.read({ through: last });
  }, [store, saw, last, opened, rootRef]);

  const away = newer || (!list.isAtEnd && list.newBelowCount > 0);
  return {
    list,
    newBelow: away ? list.newBelowCount : null,
    goToNewest: () => {
      if (newer) store.trigger.newestRequested();
      else list.scrollToEnd();
    },
    holdPlace: setPlace,
  };
}
