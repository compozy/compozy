import * as list from "@compozy/i18n/messages/session_list";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useRef } from "react";
import { toast } from "@compozy/ui";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { runSessionBatch, type SessionBatchResult } from "@/systems/session/lib/session-batch";
import {
  batchSkipNote,
  batchVerbPast,
  reportBatch,
} from "@/systems/session/lib/session-batch-feedback";
import { sessionBatchAction } from "@/systems/session/lib/session-menu-actions";
import { sessionAdoptRefusal } from "@/systems/session/lib/session-reparent";
import { sessionComputerOf, sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import type { SessionPayload } from "@/systems/session/types";
import { useMarkSessionSeen } from "@/systems/session/hooks/use-mark-session-seen";
import { useSessionReparent } from "@/systems/session/hooks/use-session-reparent";
import type { SessionBatchAdmission } from "@/systems/session/hooks/use-session-batch-admission";
import { useSessionTitleOf } from "./use-session-display-title";

type MenuBatchAction = "mark-seen" | "make-top-level" | "move-under";

const SKIP_REASON: Record<MenuBatchAction, typeof list.session_list_nothing_to_mark_as_seen> = {
  "mark-seen": list.session_list_nothing_to_mark_as_seen,
  "make-top-level": m.session_actions_not_a_nested_user_session,
  "move-under": m.session_actions_cant_move_under_it,
};

/**
 * The new selection verbs use the same mutations as rows, with one named result per failure.
 * `running` is the host's shared batch admission, held from the first mutation to settlement.
 * Singular Move under and Make top-level share the lineage boundary with batch Make top-level and
 * batch Move under: neither overlaps the other. Other batch families leave single lineage moves
 * alone.
 */
export function useSessionBatchMenuActions(
  busy: boolean,
  running: SessionBatchAdmission,
  setPendingAction: (action: MenuBatchAction | null) => void,
  onProgress: (results: readonly SessionBatchResult[]) => void,
  computerOf?: (session: SessionPayload) => ComputerId | undefined,
  computerNameOf?: (computerId: ComputerId) => string | undefined
) {
  const locale = useLocale();

  const resolveComputer = (session: SessionPayload): ComputerId | undefined => {
    const resolved = computerOf?.(session) ?? sessionComputerOf(session);
    return isRemoteComputerId(resolved) ? resolved : undefined;
  };
  const markSeen = useMarkSessionSeen();
  const titleOf = useSessionTitleOf();
  const detaching = useRef(false);
  const reparent = useSessionReparent({
    blocked: () => detaching.current,
    computerOf: resolveComputer,
  });
  const run = async (
    action: MenuBatchAction,
    sessions: readonly SessionPayload[],
    parent?: SessionPayload
  ) => {
    const lineage = action !== "mark-seen";
    if (busy || running.held() || (lineage && reparent.pending)) return;
    const parentComputer = parent ? sessionComputerOf(parent) : undefined;
    const eligible = sessions.filter(session =>
      action === "move-under"
        ? parent !== undefined &&
          sessionComputerOf(session) === parentComputer &&
          sessionAdoptRefusal(session, parent, locale) === null
        : sessionBatchAction(action, undefined, locale).eligible(session)
    );
    const skipped = new Map<string, number>();
    const skippedCount = sessions.length - eligible.length;
    if (skippedCount) skipped.set(SKIP_REASON[action]({}, { locale }), skippedCount);
    if (!eligible.length) {
      toast.info(
        m.session_actions_no_sessions_value(
          { value: batchVerbPast(action, undefined, locale) },
          { locale }
        ),
        { description: batchSkipNote(skipped, locale) }
      );
      return;
    }
    running.hold();
    detaching.current = lineage;
    setPendingAction(action);
    const act = async () => {
      const byId = new Map(eligible.map(session => [sessionRowKeyFor(session), session]));
      const results = await runSessionBatch({
        action,
        ids: eligible.map(session => sessionRowKeyFor(session)),
        sessions: eligible,
        previous: [],
        onProgress,
        execute: rowKey => {
          const session = byId.get(rowKey)!;
          const targetComputer = resolveComputer(session);
          if (action === "mark-seen") {
            return markSeen.mutateAsync(
              targetComputer ? { ...session, computerId: targetComputer } : session
            );
          }
          return action === "move-under" && parent
            ? reparent.adoptAsync(session, parent, targetComputer)
            : reparent.detachAsync(session, targetComputer);
        },
      });
      reportBatch(action, results, sessions, skipped, computerNameOf, titleOf, locale);
    };
    await act().finally(() => {
      running.release();
      detaching.current = false;
      setPendingAction(null);
    });
  };
  return {
    onMarkSeenMany: (sessions: readonly SessionPayload[]) => void run("mark-seen", sessions),
    onMakeTopLevelMany: (sessions: readonly SessionPayload[]) =>
      void run("make-top-level", sessions),
    onMoveUnderMany: (sessions: readonly SessionPayload[], parent: SessionPayload) =>
      void run("move-under", sessions, parent),
    onAdopt: reparent.adopt,
    onMakeTopLevel: reparent.detach,
  };
}
