import { Stack, useLocalSearchParams, useRouter } from "expo-router";

import type { SessionRef } from "@/data/sessions";
import { SessionMessages } from "@/features/sessions/agent-messages/session-messages";
import { useSessionMessages } from "@/features/sessions/agent-messages/use-session-messages";
import {
  sessionParams,
  sessionRefOf,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";
import { useStableHandler } from "@/lib/use-stable-handler";

/** `item` is the message to open at. With `ring`, the user asked for that one message. */
type MessagesParams = SessionRouteParams & { item?: string; ring?: string };

/** The messages between the agents of one session, as one conversation. */
export default function SessionMessagesRoute() {
  const router = useRouter();
  const params = useLocalSearchParams<MessagesParams>();
  const { title, ...screen } = useSessionMessages(sessionRefOf(params));
  // The transcript changes with each token, and a new function draws every row again.
  const openPeer = useStableHandler((ref: SessionRef, name: string) =>
    router.push({ pathname: "/session", params: { ...sessionParams(ref), title: name } })
  );
  return (
    <>
      <Stack.Screen options={{ title }} />
      <SessionMessages
        {...screen}
        target={{ itemKey: params.item ?? "", ring: params.ring === "1" }}
        onOpenPeer={openPeer}
      />
    </>
  );
}
