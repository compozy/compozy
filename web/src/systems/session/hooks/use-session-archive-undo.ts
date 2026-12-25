import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import {
  sessionArchiveUndoNote,
  undoSessionArchive,
  type SessionArchiveReceipt,
} from "../lib/session-archive-undo";
import type { SessionBatchResult } from "../lib/session-batch";
import { reportBatch, type SessionBatchFollowUp } from "../lib/session-batch-feedback";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionTrees } from "../lib/session-tree";
import type { SessionPayload } from "../types";
import { useSessionTitleOf } from "./use-session-display-title";

const NOTHING_SKIPPED: ReadonlyMap<string, number> = new Map();

/**
 * Undo for an archive the daemon confirmed. It restores the sessions and the children that the
 * archive included, not the window that the archive closed.
 */
export function useSessionArchiveUndo(
  computerNameOf?: (computerId: ComputerId) => string | undefined
) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const titleOf = useSessionTitleOf();

  const undo = async (receipt: SessionArchiveReceipt) => {
    const { results, sessions } = await undoSessionArchive(queryClient, receipt);
    if (sessions.length === 1 && results[0]?.status === "done") {
      toast.success(m.session_actions_restored_title({ title: titleOf(sessions[0]!) }, { locale }));
      return;
    }
    reportBatch("unarchive", results, sessions, NOTHING_SKIPPED, computerNameOf, titleOf, locale);
  };
  const followUp = (receipt: SessionArchiveReceipt): SessionBatchFollowUp => ({
    note: sessionArchiveUndoNote(receipt, locale),
    action: {
      label: m.session_actions_undo({}, { locale }),
      onClick: () => void undo(receipt),
    },
  });

  return {
    /** Says that one session was archived, and offers Undo. */
    offer: (session: SessionPayload, trees?: SessionTrees) => {
      const { note, action } = followUp({ sessions: [session], trees });
      toast.success(m.session_actions_archived_title({ title: titleOf(session) }, { locale }), {
        description: note,
        action,
      });
    },
    /** What the receipt of a batch adds: Undo for the sessions that it archived. */
    forBatch: (
      results: readonly SessionBatchResult[],
      sessions: readonly SessionPayload[],
      trees?: SessionTrees
    ): SessionBatchFollowUp | undefined => {
      const done = new Set(
        results.flatMap(result => (result.status === "done" ? [result.id] : []))
      );
      const archived = sessions.filter(session => done.has(sessionRowKeyFor(session)));
      return archived.length > 0 ? followUp({ sessions: archived, trees }) : undefined;
    },
  };
}
