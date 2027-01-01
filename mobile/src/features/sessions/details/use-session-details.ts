import * as m from "@compozy/i18n/messages/mobile_details";
import { useLocale } from "@compozy/i18n/react";
import * as Clipboard from "expo-clipboard";
import * as Crypto from "expo-crypto";
import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { Alert } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef, SessionsApi } from "@/data/sessions";
import { useAgentName } from "@/features/agents/session-agent-face";
import { useNow } from "@/lib/use-now";

import { contextReading } from "../composer/context-usage";
import { discardImage } from "../composer/prepare-image";
import { useFreshSessionsList } from "../list/use-sessions-list";
import { SessionStore } from "../session-store";
import { openSessionStore } from "./open-sessions";
import { sessionDetails } from "./session-details-model";
import { usageContext, usageFacts } from "./session-usage";
import { useOpenSessionActions } from "./use-open-session-actions";

const readUsage = (api: SessionsApi, ref: SessionRef) => api.usage(ref);
/** Only the counts. The changes screen reads the files. */
const readChanges = async (api: SessionsApi, ref: SessionRef) => (await api.changes(ref)).totals;

/** The details of one session, live while the sheet is open. Null until the session loads. */
export function useSessionDetails(ref: SessionRef, onClosed: () => void) {
  const { sessions, storage } = useDataSource();
  const now = useNow();
  const locale = useLocale();
  // The screen below the sheet already reads the session. Without it, the sheet reads by itself.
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
  const { summary, entries, stopping, status } = useSyncExternalStore(
    store.subscribe,
    store.getSnapshot
  );
  const { computerName, live, staleLabel, listed, target, verbs, onAction } = useOpenSessionActions(
    {
      session: ref,
      store,
      summary,
      onClosed,
    }
  );
  // The sheet shows the state of the child sessions from the list.
  useFreshSessionsList();
  const agentLabel = useAgentName({ ...ref, agentName: summary?.agent_name ?? "" });
  const moment = { live, turnRunning: summary?.turn_running ?? false };
  const usage = useSessionRead(ref, moment, readUsage);
  const changes = useSessionRead(ref, moment, readChanges);
  const reported = useMemo(() => contextReading(entries), [entries]);

  const stop = useCallback(() => {
    Alert.alert(
      m.mobile_details_stop_turn_title({}, { locale }),
      m.mobile_details_stop_turn_text({}, { locale }),
      [
        { text: m.mobile_details_cancel({}, { locale }), style: "cancel" },
        {
          text: m.mobile_details_stop({}, { locale }),
          style: "destructive",
          onPress: async () => {
            if (await store.cancelTurn()) return;
            Alert.alert(
              m.mobile_details_stop_failed_title({ computer: computerName }, { locale }),
              m.mobile_details_stop_failed_text({}, { locale })
            );
          },
        },
      ]
    );
  }, [computerName, locale, store]);

  return {
    unreachable: status === "unreachable",
    computerName,
    live,
    target,
    verbs,
    onAction,
    // The transcript follows the turn, so its report is the newest one.
    context: reported ?? (usage && usageContext(usage)),
    usage: usage ? usageFacts(usage, locale) : [],
    changes,
    stopping,
    details:
      target &&
      sessionDetails({
        computerId: ref.computerId,
        summary: target.session,
        listed,
        staleLabel,
        agentLabel,
        now,
        locale,
      }),
    onStop: summary?.turn_running ? stop : undefined,
    onCopyBranch: (branch: string) => Clipboard.setStringAsync(branch).catch(() => false),
  };
}

/**
 * A read that only this sheet needs. It runs again when a turn starts or ends. The answer stays in
 * memory, and the last one stays after a failure. Null without an answer.
 */
function useSessionRead<Answer>(
  ref: SessionRef,
  { live, turnRunning }: { live: boolean; turnRunning: boolean },
  read: (api: SessionsApi, ref: SessionRef) => Promise<Answer>
): Answer | null {
  const { sessions } = useDataSource();
  const { computerId, workspaceId, sessionId } = ref;
  const [answer, setAnswer] = useState<Answer | null>(null);
  useEffect(() => {
    if (!live) return;
    let current = true;
    read(sessions, { computerId, workspaceId, sessionId }).then(
      next => {
        if (current) setAnswer(next);
      },
      () => undefined
    );
    return () => {
      current = false;
    };
  }, [sessions, read, computerId, workspaceId, sessionId, live, turnRunning]);
  return answer;
}
