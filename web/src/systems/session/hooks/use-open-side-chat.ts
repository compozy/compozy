import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { createClientId } from "@/lib/client-id";

import { SessionApiError } from "../adapters/session-api-errors";
import { SessionDeriveCommittedError } from "../adapters/session-derive-api";
import {
  openSessionSide,
  type OpenSessionSideRequest,
  type OpenSessionSideResult,
} from "../adapters/session-side-api";
import { findSideDraft } from "../contexts/session-side-panel-state";
import type { SessionWindowDrawerStore } from "../contexts/session-window-drawer-store";
import { sessionKeys } from "../lib/query-keys";
import { newSideDraftId, SIDE_CHAT_COPY } from "../lib/session-side";
import { isSessionSidesQuery } from "../lib/session-side-query-options";

/**
 * How an open settled: `opened` (the panel shows the side chat), `failed` (the draft keeps the
 * question with Retry), or `refused` (nothing was created; the reason reaches the operator and the
 * question stays where it was typed).
 */
export type SideChatOpenOutcome = "opened" | "failed" | "refused";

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

function failureMessage(error: unknown): string {
  return error instanceof SessionApiError && error.code !== null && error.message.trim() !== ""
    ? error.message
    : SIDE_CHAT_COPY.openFailed;
}

function sideSessionId(result: OpenSessionSideResult): string {
  return result.session?.id ?? result.derived.child_session_id;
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

  const send = async (
    draftId: string,
    input: SideChatOpenInput,
    key: string,
    fromMain: boolean
  ): Promise<SideChatOpenOutcome> => {
    store.trigger.sideDraftRequested({
      draftId,
      opening: { key, message: input.message.trim(), error: null },
    });
    try {
      const result = await mutation.mutateAsync(openRequest(input, key));
      store.trigger.sideDraftSettled({ key, id: sideSessionId(result) });
      return "opened";
    } catch (error) {
      if (!isRefusal(error)) {
        store.trigger.sideDraftFailed({ key, error: failureMessage(error) });
        return "failed";
      }
      onRefused(failureMessage(error));
      // A question typed in the main composer stays there; its stand-in draft leaves the panel.
      if (fromMain) {
        store.trigger.sideDraftDiscarded({ draftId, openIds: [] });
        store.trigger.sideHidden();
      } else store.trigger.sideDraftFailed({ key, error: null });
      return "refused";
    }
  };

  /** Sends draft `draftId` with `input`; a draft already on its way is that same request. */
  const openDraft = (draftId: string, input: SideChatOpenInput): Promise<SideChatOpenOutcome> => {
    const draft = findSideDraft(store.getSnapshot().context.side, draftId);
    if (!draft) return Promise.resolve("refused");
    if (draft.opening && draft.opening.error === null) return Promise.resolve("opened");
    return send(draftId, input, draft.opening?.key ?? newSideChatKey(), false);
  };

  /**
   * `/side <question>` from the main composer: a stand-in draft shows the question while it opens.
   * The files it carries are staged on that draft too, so Retry after a failure sends them again.
   */
  const openFromMain = (
    input: SideChatOpenInput,
    files: readonly SideChatStagedFile[] = []
  ): Promise<SideChatOpenOutcome> => {
    const target = stageMainDraft(input.message, files);
    return send(
      target,
      { ...input, attachments: files.map(file => file.serverId) },
      newSideChatKey(),
      true
    );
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

  /** Re-sends a failed draft with its original key and the same payload. */
  const retry = (draftId: string, input: SideChatOpenInput) => {
    const draft = findSideDraft(store.getSnapshot().context.side, draftId);
    if (!draft?.opening || draft.opening.error === null) return;
    void send(draftId, input, draft.opening.key, false);
  };

  return {
    openDraft,
    openFromMain,
    /** A bare `/side` with files: a draft that holds them, nothing sent yet. */
    stageMainDraft,
    retry,
    pending: mutation.isPending,
  };
}
