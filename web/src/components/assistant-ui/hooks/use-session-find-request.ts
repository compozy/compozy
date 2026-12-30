import { useSelector } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  useSessionTranscriptOutline,
  type SessionFindModel,
} from "@/systems/session/hooks/use-session-navigation";
import { sessionFindRequestStore } from "@/systems/session/lib/session-find-request";
import { normalizeTranscriptSearchQuery } from "@/systems/session/lib/session-navigation";
import { sessionRowKey } from "@/systems/session/lib/session-row-ref";

interface SessionFindRequestOptions {
  workspaceId: string;
  sessionId: string;
  /** The transcript has its first page: a jump can measure rows and load older ones. */
  ready: boolean;
  find: SessionFindModel;
  findOpen: boolean;
  /** Opens Find on the words of a search. */
  openFind: (text: string) => void;
}

type FindAnswer = Pick<
  SessionFindModel,
  "answered" | "isError" | "isFetching" | "matches" | "truncated"
>;

/**
 * What the answer says about the wanted message: go to it, keep waiting, or stay. A list that was
 * cut or that failed cannot say that the message is gone, so the jump looks for it in the history.
 */
function findRequestStep(find: FindAnswer, sequence: number | null): "jump" | "wait" | "stay" {
  if (!find.answered) return "wait";
  if (sequence === null) return "stay";
  if (find.matches.some(match => match.sequence === sequence)) return "jump";
  if (find.isFetching) return "wait";
  return find.isError || find.truncated ? "jump" : "stay";
}

/**
 * Opens a session at a message of a search, one time: Find gets the words, and the message becomes
 * the active match through Find's own jump, which loads older pages. The reader stops it by closing
 * Find, by using its shortcut or by typing another text.
 */
export function useSessionFindRequest({
  workspaceId,
  sessionId,
  ready,
  find,
  findOpen,
  openFind,
}: SessionFindRequestOptions) {
  const computerId = useCurrentComputerId();
  const session = sessionRowKey({ computerId, sessionId });
  const request = useSelector(sessionFindRequestStore, snapshot =>
    snapshot.context.request?.session === session ? snapshot.context.request : null
  );
  const locale = useLocale();
  // Resolve a turn only after the session has passed its workspace access checks.
  const outline = useSessionTranscriptOutline({
    workspaceId,
    sessionId,
    enabled: ready && !!request?.turnId,
  });
  const begin = useEffectEvent((key: number) => {
    const pending = sessionFindRequestStore.getSnapshot().context.request;
    if (pending?.key !== key || pending.phase !== "requested") return;
    if (pending.turnId) {
      const row = outline.data?.entries.find(entry => entry.turn_id === pending.turnId);
      sessionFindRequestStore.trigger.settled({ key });
      if (row) find.jumpTo(row.sequence);
      else
        toast.error(outline.error?.message ?? m.session_list_search_preview_gone({}, { locale }));
      return;
    }
    if (normalizeTranscriptSearchQuery(pending.text) === "") {
      // A file or a command has no words, so Find has nothing to answer. The place is known.
      sessionFindRequestStore.trigger.settled({ key });
      if (pending.sequence !== null) find.jumpTo(pending.sequence);
      return;
    }
    openFind(pending.text);
    sessionFindRequestStore.trigger.searching({ key });
  });
  const waitingForTurn = request?.turnId && (outline.isPending || outline.isFetching);
  const requestedKey =
    ready && !waitingForTurn && request?.phase === "requested" ? request.key : null;
  useEffect(() => {
    if (requestedKey === null) return undefined;
    // The rows of a window that just opened commit first.
    const frame = requestAnimationFrame(() => begin(requestedKey));
    return () => cancelAnimationFrame(frame);
  }, [requestedKey]);

  const finding = findOpen && find.mode === "words";
  const searching = finding && request?.phase === "searching" ? request : null;
  const replaced =
    searching !== null && find.committedQuery !== normalizeTranscriptSearchQuery(searching.text);
  const step = searching === null || replaced ? "wait" : findRequestStep(find, searching.sequence);
  const settle = useEffectEvent((key: number, jump: boolean) => {
    const sequence = searching?.sequence ?? null;
    sessionFindRequestStore.trigger.settled({ key });
    if (jump && sequence !== null) find.jumpTo(sequence);
  });
  const searchingKey = searching?.key ?? null;
  useEffect(() => {
    if (searchingKey === null) return;
    if (replaced) settle(searchingKey, false);
    else if (step !== "wait") settle(searchingKey, step === "jump");
  }, [replaced, searchingKey, step]);

  const cancel = () => {
    if (request !== null) sessionFindRequestStore.trigger.settled({ key: request.key });
  };
  // A conversation that closes takes the search it began with it.
  const abandon = useEffectEvent(() => {
    if (request?.phase === "searching") cancel();
  });
  useEffect(() => () => abandon(), []);

  return { cancel };
}
