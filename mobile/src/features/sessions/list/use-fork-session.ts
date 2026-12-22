import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useRouter } from "expo-router";
import { useCallback } from "react";
import { Alert } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef } from "@/data/sessions";

import { actionFailureReason } from "./session-action-failure";
import { forkSession, type ForkOptions } from "./session-fork";
import { sessionNoticeStoreFor, type SessionNotice } from "./session-notice-store";
import { sessionParams } from "./session-sheet-routes";
import { reloadSessions } from "./session-verbs";

/** Forks a session, or one message of it, and opens the new session. True after it opened. */
export function useForkSession() {
  const { sessions: api } = useDataSource();
  const router = useRouter();
  return useCallback(
    async (ref: SessionRef, options?: ForkOptions): Promise<boolean> => {
      const notices = sessionNoticeStoreFor(api);
      const notice: SessionNotice = { kind: "forking", busy: true };
      notices.show(notice);
      try {
        const fork = await forkSession(api, ref, options);
        notices.clear(notice);
        if (!fork) return false;
        void reloadSessions(api, ref.computerId);
        router.push({ pathname: "/session", params: sessionParams(fork) });
        return true;
      } catch (cause) {
        notices.clear(notice);
        const locale = getLocale();
        Alert.alert(m.mobile_list_couldnt_fork({}, { locale }), actionFailureReason(cause, locale));
        return false;
      }
    },
    [api, router]
  );
}
