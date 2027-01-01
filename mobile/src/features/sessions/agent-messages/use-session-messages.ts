import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import * as Crypto from "expo-crypto";
import { useMemo, useState, useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef } from "@/data/sessions";
import { useAgentInk, useAgentName } from "@/features/agents/session-agent-face";
import { useStableHandler } from "@/lib/use-stable-handler";

import { discardImage } from "../composer/prepare-image";
import { openSessionStore } from "../details/open-sessions";
import { useFreshSessionsList } from "../list/use-sessions-list";
import { SessionStore } from "../session-store";
import { agentMessagesOf } from "../transcript/agent-messages";
import type { SessionMessagesProps } from "./session-messages";

/** The messages between agents of one session, live while the screen is open. */
export function useSessionMessages(
  ref: SessionRef
): { title: string } & Omit<SessionMessagesProps, "target" | "onOpenPeer"> {
  const { sessions, storage } = useDataSource();
  const locale = useLocale();
  // The name of an agent, and whether it holds its messages, come from the list.
  useFreshSessionsList();
  // The screen below this one already reads the session. Without it, this screen reads by itself.
  const [store] = useState(
    () =>
      openSessionStore(ref) ??
      new SessionStore(ref, {
        api: sessions,
        storage,
        createId: () => Crypto.randomUUID(),
        discardImage,
      })
  );
  const { status, entries, summary, atStart, loadingOlder, olderFailed } = useSyncExternalStore(
    store.subscribe,
    store.getSnapshot
  );
  const running = summary?.turn_running ?? false;
  const messages = useMemo(() => entries.map(({ message }) => message), [entries]);
  const talk = useMemo(
    () => agentMessagesOf(messages, { atStart, running }),
    [messages, atStart, running]
  );
  const agent = {
    computerId: ref.computerId,
    workspaceId: ref.workspaceId,
    agentName: summary?.agent_name ?? "",
  };
  const label = useAgentName(agent);
  const loadOlder = useStableHandler(() => void store.loadOlder());
  const ink = useAgentInk(agent);
  return {
    title: label && m.transcript_messages_agent_drawer_title({ agent: label }, { locale }),
    status,
    talk,
    messages,
    self: { session: ref, agentName: agent.agentName, label, ink },
    older: {
      available: !atStart,
      loading: loadingOlder,
      failed: olderFailed,
      onLoad: loadOlder,
    },
    loadAttachment: store.loadAttachment,
    onRetry: () => void store.connect(),
  };
}
