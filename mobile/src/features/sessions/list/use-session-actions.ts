import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useRouter } from "expo-router";
import { useCallback } from "react";
import { Alert } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";
import { useAppLock } from "@/features/lock/app-lock-provider";

import { actionFailureReason, archiveNeedsStop } from "./session-action-failure";
import type { SessionAction } from "./session-menu";
import { sessionNoticeStoreFor, type SessionNoticeText } from "./session-notice-store";
import { sessionSheetHref, type SessionTarget } from "./session-sheet-routes";
import { askToStop, askTree, type TreeVerb } from "./session-tree-choice";
import {
  resumeSession,
  runSessionVerb,
  unarchiveSessions,
  verbFailed,
  type DirectVerb,
} from "./session-verbs";
import { useForkSession } from "./use-fork-session";

/** "open" belongs to the screen, because each one opens a session in its own way. */
export type SessionVerb = Exclude<SessionAction, "open">;

function reportFailure(verb: DirectVerb, cause: unknown): void {
  const locale = getLocale();
  Alert.alert(verbFailed(verb, locale), actionFailureReason(cause, locale));
}

/** Calls a verb and says why it failed. A call that the user stopped answers false. */
async function attempt(verb: DirectVerb, call: () => Promise<boolean | void>): Promise<boolean> {
  try {
    return (await call()) !== false;
  } catch (cause) {
    reportFailure(verb, cause);
    return false;
  }
}

/** Offers "Undo" for a few seconds after a session left the list. */
function offerUndo(
  api: SessionsApi,
  text: SessionNoticeText,
  verb: "unarchive" | "resume",
  undo: () => Promise<void>
): void {
  sessionNoticeStoreFor(api).show({ ...text, onUndo: () => void attempt(verb, undo) });
}

/** The "Undo" of "Move to Later", after its sheet closed. */
export function offerLaterUndo(api: SessionsApi, ref: SessionRef): void {
  offerUndo(api, { kind: "later" }, "resume", () => resumeSession(api, ref));
}

/** Archives or deletes. False when the user keeps a session that was not stopped after all. */
async function runTreeVerb(
  api: SessionsApi,
  verb: TreeVerb,
  target: SessionTarget,
  children: readonly SessionSummary[]
): Promise<boolean> {
  try {
    await runSessionVerb(api, verb, target, { children });
    return true;
  } catch (cause) {
    if (!archiveNeedsStop(cause)) throw cause;
  }
  if (!(await askToStop(target.session))) return false;
  await runSessionVerb(api, verb, target, { children, stop: true });
  return true;
}

/**
 * Archives or deletes a session after the questions of the verb. `check` is the last one: the
 * biometrics or the passcode of a delete.
 */
async function endSession(
  api: SessionsApi,
  verb: TreeVerb,
  target: SessionTarget,
  check: () => Promise<boolean>
): Promise<boolean> {
  let children: SessionSummary[] | null;
  try {
    children = await askTree(api, verb, target);
  } catch (cause) {
    reportFailure(verb, cause);
    return false;
  }
  if (!children || !(await check())) return false;
  const taken = children;
  const done = await attempt(verb, () => runTreeVerb(api, verb, target, taken));
  if (done && verb === "archive") {
    offerUndo(api, { kind: "archived", count: taken.length + 1 }, "unarchive", () =>
      unarchiveSessions(api, target.ref, taken)
    );
  }
  return done;
}

/**
 * Runs the verbs of the session menu for every screen: the list, the header of an open session, and
 * its details. The answer is true when the verb is done. It is false when the user stopped it, when
 * it failed, and when it opened its own sheet. A failure puts the old state back and says why.
 */
export function useSessionActions() {
  const { sessions: api } = useDataSource();
  const { available: phoneLocks, confirm } = useAppLock();
  const router = useRouter();
  const fork = useForkSession();
  return useCallback(
    async (action: SessionVerb, target: SessionTarget): Promise<boolean> => {
      switch (action) {
        case "rename":
        case "labels":
        case "later":
          router.push(sessionSheetHref(action, target));
          return false;
        case "fork":
          return fork(target.ref, { worktreeId: target.session.worktree_id });
        case "archive":
          return endSession(api, action, target, async () => true);
        case "delete":
          return endSession(api, action, target, async () => {
            // The check runs right before the call, whatever the last one was (Business Rule 18c).
            const locale = getLocale();
            if (phoneLocks) {
              return confirm(m.mobile_list_confirm_delete({}, { locale }), { always: true });
            }
            Alert.alert(
              verbFailed("delete", locale),
              m.mobile_list_set_screen_lock({}, { locale })
            );
            return false;
          });
        default:
          return attempt(action, () => runSessionVerb(api, action, target));
      }
    },
    [api, confirm, fork, phoneLocks, router]
  );
}
