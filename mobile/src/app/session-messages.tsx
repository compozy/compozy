import { Stack, useLocalSearchParams, useRouter } from "expo-router";

import { SessionMessages } from "@/features/sessions/agent-messages/session-messages";
import { useSessionMessages } from "@/features/sessions/agent-messages/use-session-messages";
import {
  sessionParams,
  sessionRefOf,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";

/** `item` is the message to open at. With `ring`, the user asked for that one message. */
type MessagesParams = SessionRouteParams & { item?: string; ring?: string };

/** The messages between the agents of one session, as one conversation. */
export default function SessionMessagesRoute() {
  const router = useRouter();
  const params = useLocalSearchParams<MessagesParams>();
  const { title, ...screen } = useSessionMessages(sessionRefOf(params));
  return (
    <>
      <Stack.Screen options={{ title }} />
      <SessionMessages
        {...screen}
        target={{ itemKey: params.item ?? "", ring: params.ring === "1" }}
        onOpenPeer={(ref, name) =>
          router.push({ pathname: "/session", params: { ...sessionParams(ref), title: name } })
        }
      />
    </>
  );
}
