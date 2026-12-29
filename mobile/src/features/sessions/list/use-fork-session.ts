import { getLocale } from "@compozy/i18n";
import * as composer from "@compozy/i18n/messages/mobile_composer";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useRouter } from "expo-router";
import { useCallback } from "react";
import { Alert } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef, SessionsApi } from "@/data/sessions";

import { openSessionStore } from "../details/open-sessions";
import {
  missingWorktreeText,
  repairFailure,
  repairFailureText,
  repairWorktree,
  worktreeName,
} from "../worktree-repair";
import { actionFailureReason } from "./session-action-failure";
import { forkSession } from "./session-fork";
import { sessionNoticeStoreFor, type SessionNotice } from "./session-notice-store";
import { sessionParams } from "./session-sheet-routes";
import { reloadSessions } from "./session-verbs";

export function confirmForkRepair(name?: string) {
  const locale = getLocale();
  return new Promise<boolean>(resolve => {
    Alert.alert(
      missingWorktreeText(name, locale),
      composer.mobile_composer_worktree_effect({}, { locale }),
      [
        {
          text: composer.mobile_composer_cancel({}, { locale }),
          style: "cancel",
          onPress: () => resolve(false),
        },
        {
          text: composer.mobile_composer_worktree_fork({}, { locale }),
          onPress: () => resolve(true),
        },
      ],
      { cancelable: true, onDismiss: () => resolve(false) }
    );
  });
}

async function repairFork(api: SessionsApi, ref: SessionRef, expected: string | undefined) {
  const notices = sessionNoticeStoreFor(api);
  const progress: SessionNotice = { kind: "changingFolder", busy: true };
  try {
    const summary = await api.get(ref);
    const locale = getLocale();
    if (!expected || expected !== summary.worktree_id) {
      Alert.alert(m.mobile_list_couldnt_fork({}, { locale }), repairFailureText("changed", locale));
      return false;
    }
    // The computer restored this same folder after the refusal. Retry only the fork.
    if (summary.worktree_missing === false) return true;
    const confirmed = await confirmForkRepair(worktreeName(summary));
    if (!confirmed) return false;
    notices.show(progress);
    const result = await repairWorktree(api, ref, expected);
    if (result.kind === "changed") {
      Alert.alert(m.mobile_list_couldnt_fork({}, { locale }), repairFailureText("changed", locale));
      return false;
    }
    const store = openSessionStore(ref);
    if (result.kind === "unbound") store?.acceptWorktreeChange(expected, result.updated, "fork");
    store?.refresh();
    return true;
  } catch (cause) {
    const locale = getLocale();
    Alert.alert(
      m.mobile_list_couldnt_fork({}, { locale }),
      repairFailureText(repairFailure(cause), locale)
    );
    return false;
  } finally {
    notices.clear(progress);
  }
}

/** Forks a session, or one message of it, and opens the new session. True after it opened. */
export function useForkSession() {
  const { sessions: api } = useDataSource();
  const router = useRouter();
  return useCallback(
    async (
      ref: SessionRef,
      options?: { messageId?: string; worktreeId?: string }
    ): Promise<boolean> => {
      const notices = sessionNoticeStoreFor(api);
      const notice: SessionNotice = { kind: "forking", busy: true };
      notices.show(notice);
      try {
        const fork = await forkSession(api, ref, {
          messageId: options?.messageId,
          repairWorktree: async () => {
            notices.clear(notice);
            const repaired = await repairFork(api, ref, options?.worktreeId);
            if (repaired) notices.show(notice);
            return repaired;
          },
        });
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
