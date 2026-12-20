import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { createClientId } from "@/lib/client-id";

import { SessionApiError } from "../adapters/session-api-errors";
import { SessionDeriveCommittedError } from "../adapters/session-derive-api";
import {
  openSessionSide,
  type OpenSessionSideRequest,
  type OpenSessionSideResult,
} from "../adapters/session-side-api";
import { findSideDraft, sideDraftSending } from "../contexts/session-side-panel-state";
import type { SessionWindowDrawerStore } from "../contexts/session-window-drawer-store";
import { sessionKeys } from "../lib/query-keys";
import { newSideDraftId, sideChatCopy } from "../lib/session-side";
import { isSessionSidesQuery } from "../lib/session-side-query-options";

/**
 * How an open settled: `opened` (the panel shows the side chat), `failed` (the draft keeps the
 * question with Retry), or `refused` (nothing was created; the reason reaches the operator and the
 * question stays where it was typed).
 */
export type SideChatOpenOutcome = "opened" | "failed" | "refused";

/**
 * How a `/side` typed in the main composer settled: `opened` once its side chat exists, through
 * Retry too; `refused` when nothing was sent for it (a refusal, a discarded draft, or an edited
 * send that replaced it), so the composer keeps what was typed.
 */
export type SideChatMainOutcome = "opened" | "refused";

/** What a side chat opens with: the question, staged files, and agent/runtime overrides. */
export interface SideChatOpenInput {
  message: string;
  /** Server ids of files staged under the source session. */
  attachments?: readonly string[];
  agentName?: string;
  runtime?: OpenSessionSideRequest["runtime"];
}

/** A file the main composer already saved, carried into a side chat draft. */
export interface SideChatStagedFile {
  serverId: string;
  name: string;
  mimeType: string;
  bytes: number;
}

export function newSideChatKey(): string {
  return `web-side-${createClientId()}`;
}

/** A daemon refusal that created nothing: empty, archived or unsupported source, nested side. */
function isRefusal(error: unknown): error is SessionApiError {
  return (
    error instanceof SessionApiError &&
    !(error instanceof SessionDeriveCommittedError) &&
    error.status >= 400 &&
    error.status < 500
  );
}

function failureMessage(error: unknown, locale: Locale): string {
  return error instanceof SessionApiError && error.code !== null && error.message.trim() !== ""
    ? error.message
    : sideChatCopy(locale).openFailed;
}

function sideSessionId(result: OpenSessionSideResult): string {
  return result.session?.id ?? result.derived.child_session_id;
}

/** The same question, files, agent and runtime, whatever the key. */
function sameRequest(a: OpenSessionSideRequest, b: OpenSessionSideRequest): boolean {
  return (
    JSON.stringify({ ...a, idempotency_key: "" }) === JSON.stringify({ ...b, idempotency_key: "" })
  );
}

function openRequest(input: SideChatOpenInput, key: string): OpenSessionSideRequest {
  const message = input.message.trim();
  return {
    idempotency_key: key,
    ...(message ? { message } : {}),
    ...(input.attachments?.length ? { attachments: [...input.attachments] } : {}),
    ...(input.agentName ? { agent_name: input.agentName } : {}),
    ...(input.runtime ? { runtime: input.runtime } : {}),
  };
}

/**
 * The one open mutation behind `/side` and `/btw` on both submit paths, a draft's first question,
 * and Retry (`_uiux.md` Component plan). Each draft carries its own key while its request is on
 * the way (`openingByKey`): a second send of the same draft is the same request, and Retry re-sends
 * the same key, so the same side chat receives the question once.
 */
export function useOpenSideChat({
  workspaceId,
  sessionId,
  store,
  onRefused,
}: {
  workspaceId: string;
  sessionId: string;
  store: SessionWindowDrawerStore;
  /** A refusal's reason, for the host to show where the question was typed. */
  onRefused: (message: string) => void;
}) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const keys = sessionKeys.forComputer(computerId);
  const mutation = useMutation<OpenSessionSideResult, Error, OpenSessionSideRequest>({
    mutationFn: body => openSessionSide(workspaceId, sessionId, body, undefined, computerId),
    onSuccess: result => {
      const side = result.session;
      if (side) queryClient.setQueryData(keys.detail(workspaceId, side.id), side);
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        predicate: query => isSessionSidesQuery(query.queryKey, sessionId, computerId),
      });
    },
  });

  /**
   * The main composer submissions still waiting on their side chat, by request key. A failed open
   * keeps waiting: Retry sends the same request, and only its outcome releases the composer.
   */
  const mainWaiters = useRef(new Map<string, (outcome: SideChatMainOutcome) => void>());
  const settleMain = (key: string, outcome: SideChatMainOutcome) => {
    const resolve = mainWaiters.current.get(key);
    if (!resolve) return;
    mainWaiters.current.delete(key);
    resolve(outcome);
  };
  // A window that closes lets every waiting composer go with what was typed.
  useEffect(() => {
    const waiters = mainWaiters.current;
    return () => {
      for (const resolve of waiters.values()) resolve("refused");
      waiters.clear();
    };
  }, []);

  /** A refusal of a `/side` typed in the main composer: its stand-in draft leaves the panel. */
  const dropMainStandIn = (key: string) => {
    const side = store.getSnapshot().context.side;
    const standIn = side.drafts.find(draft => draft.opening?.key === key);
    if (!standIn) return;
    // What the operator wrote in the panel since stays there, editable.
    if (standIn.opening?.edited) {
      store.trigger.sideDraftFailed({ key, error: null });
      return;
    }
    // The panel hides only while it still shows the stand-in, never over a draft or side chat
    // the operator chose since.
    const showing = side.open && side.view?.kind === "draft" && side.view.draftId === standIn.id;
    store.trigger.sideDraftDiscarded({ draftId: standIn.id, openIds: [] });
    if (showing) store.trigger.sideHidden();
  };

  /** `retried` re-sends the frozen request: edits made since still differ from it. */
  const send = async (
    draftId: string,
    request: OpenSessionSideRequest,
    retried = false
  ): Promise<SideChatOpenOutcome> => {
    const key = request.idempotency_key;
    const fromMain = mainWaiters.current.has(key);
    const before = findSideDraft(store.getSnapshot().context.side, draftId)?.opening;
    const edited = retried && before?.key === key && before.edited;
    store.trigger.sideDraftRequested({
      draftId,
      opening: { key, message: request.message ?? "", request, error: null, edited },
    });
    try {
      const result = await mutation.mutateAsync(request);
      settleMain(key, "opened");
      store.trigger.sideDraftSettled({ key, id: sideSessionId(result) });
      return "opened";
    } catch (error) {
      if (!isRefusal(error)) {
        store.trigger.sideDraftFailed({ key, error: failureMessage(error, locale) });
        return "failed";
      }
      onRefused(failureMessage(error, locale));
      // A question typed in the main composer stays there.
      if (fromMain) {
        settleMain(key, "refused");
        dropMainStandIn(key);
      } else store.trigger.sideDraftFailed({ key, error: null });
      return "refused";
    }
  };

  /**
   * Sends draft `draftId` with `input`; a draft already on its way is that same request. After a
   * failure, the unchanged request keeps its key, and an edited one is a new request with a new key.
   */
  const openDraft = (draftId: string, input: SideChatOpenInput): Promise<SideChatOpenOutcome> => {
    const draft = findSideDraft(store.getSnapshot().context.side, draftId);
    if (!draft) return Promise.resolve("refused");
    if (sideDraftSending(draft)) return Promise.resolve("opened");
    const previous = draft.opening?.request;
    const fresh = openRequest(input, newSideChatKey());
    if (previous && sameRequest(previous, fresh)) return send(draftId, previous);
    // An edited send replaces the earlier request: a main composer waiting on it keeps its draft.
    if (previous) settleMain(previous.idempotency_key, "refused");
    return send(draftId, fresh);
  };

  /**
   * `/side <question>` from the main composer: a stand-in draft shows the question while it opens.
   * The files it carries are staged on that draft too, so Retry after a failure sends them again.
   * It settles once the side chat opens, through Retry too, or once nothing is sent for it: the
   * composer holds the submission until then, so a lost response never opens a second side chat.
   */
  const openFromMain = (
    input: SideChatOpenInput,
    files: readonly SideChatStagedFile[] = []
  ): Promise<SideChatMainOutcome> => {
    const target = stageMainDraft(input.message, files);
    const request = openRequest(
      { ...input, attachments: files.map(file => file.serverId) },
      newSideChatKey()
    );
    const outcome = new Promise<SideChatMainOutcome>(resolve => {
      mainWaiters.current.set(request.idempotency_key, resolve);
    });
    void send(target, request);
    return outcome;
  };

  /** Opens (or reuses) a draft holding `text` and the saved `files` from the main composer. */
  const stageMainDraft = (text: string, files: readonly SideChatStagedFile[]): string => {
    const draftId = newSideDraftId();
    // An empty draft already open is reused, so the question lands in the draft on screen.
    store.trigger.sideDraftOpened({ draftId });
    const view = store.getSnapshot().context.side.view;
    const target = view?.kind === "draft" ? view.draftId : draftId;
    store.trigger.sideDraftEdited({ draftId: target, text });
    for (const file of files) {
      store.trigger.sideDraftAttachmentStaged({
        draftId: target,
        attachment: {
          localId: `main-${file.serverId}`,
          serverId: file.serverId,
          name: file.name,
          mimeType: file.mimeType,
          bytes: file.bytes,
          state: "ready",
        },
      });
    }
    return target;
  };

  /** Re-sends a failed draft's frozen request: the same key and the same payload. */
  const retry = (draftId: string) => {
    const draft = findSideDraft(store.getSnapshot().context.side, draftId);
    if (!draft?.opening || draft.opening.error === null) return;
    void send(draftId, draft.opening.request, true);
  };

  /**
   * Discards a draft; a main composer waiting on its request keeps what was typed. A draft whose
   * request is on its way stays: that request may still open its side chat.
   */
  const discard = (draftId: string, openIds: readonly string[]) => {
    const draft = findSideDraft(store.getSnapshot().context.side, draftId);
    if (draft && sideDraftSending(draft)) return;
    const key = draft?.opening?.key;
    if (key) settleMain(key, "refused");
    store.trigger.sideDraftDiscarded({ draftId, openIds });
  };

  return {
    openDraft,
    openFromMain,
    retry,
    discard,
    pending: mutation.isPending,
  };
}
