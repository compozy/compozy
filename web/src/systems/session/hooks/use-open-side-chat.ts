import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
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
import {
  findOpeningDraft,
  findSideDraft,
  sideDraftSending,
} from "../contexts/session-side-panel-state";
import type { SessionWindowDrawerStore } from "../contexts/session-window-drawer-store";
import { sessionKeys } from "../lib/query-keys";
import { attachToSessionComposer } from "../lib/session-composer-append";
import { newSideDraftId, sideChatCopy } from "../lib/session-side";
import { isSessionSidesQuery } from "../lib/session-side-query-options";
import { useKeptSideDrafts } from "./use-kept-side-drafts";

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

/** The failed request that the operator returned to the composer and sends again without a change. */
function repeatedRequest(
  input: SideChatOpenInput,
  returned: OpenSessionSideRequest | null
): OpenSessionSideRequest | null {
  if (!returned) return null;
  const request = openRequest(input, returned.idempotency_key);
  return JSON.stringify(request) === JSON.stringify(returned) ? returned : null;
}

/**
 * The one open request behind `/side` and `/btw`, a draft's first question, and Retry (`_uiux.md`
 * Component plan). A send moves the question from the composer to the panel's conversation at once.
 * Each draft carries its own key while its request is on the way: a second send of the same draft
 * is the same request, and Retry re-sends the same key, so one side chat gets the question once.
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
  /** The daemon refused the question and created nothing: it is back in the draft's composer. */
  onRefused: (message: string) => void;
}) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const keys = sessionKeys.forComputer(computerId);
  const { mutateAsync } = useMutation<OpenSessionSideResult, Error, OpenSessionSideRequest>({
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

  const { keepIfClosed } = useKeptSideDrafts(sessionId, store);

  /** The draft becomes side chat `sideId`; text typed since the send moves to its composer. */
  const settle = (key: string, sideId: string) => {
    const typed = findOpeningDraft(store.getSnapshot().context.side, key)?.text ?? "";
    if (typed.trim() !== "") attachToSessionComposer(sideId, computerId, { text: typed });
    store.trigger.sideDraftSettled({ key, id: sideId });
  };

  const send = async (request: OpenSessionSideRequest) => {
    const key = request.idempotency_key;
    try {
      settle(key, sideSessionId(await mutateAsync(request)));
    } catch (error) {
      // The side chat exists, and it shows what happened to its question.
      if (error instanceof SessionDeriveCommittedError) {
        settle(key, error.childSessionId);
        return;
      }
      const draftId = findOpeningDraft(store.getSnapshot().context.side, key)?.id;
      if (isRefusal(error)) {
        store.trigger.sideDraftQuestionReturned({ key });
        onRefused(failureMessage(error, locale));
      } else {
        store.trigger.sideDraftFailed({ key, error: failureMessage(error, locale) });
      }
      keepIfClosed(draftId);
    }
  };

  /** Sends draft `draftId` with `input`. A draft that holds a sent question sends nothing. */
  const openDraft = (draftId: string, input: SideChatOpenInput) => {
    const draft = findSideDraft(store.getSnapshot().context.side, draftId);
    if (!draft || draft.opening) return;
    const request = repeatedRequest(input, draft.returned) ?? openRequest(input, newSideChatKey());
    store.trigger.sideDraftRequested({ draftId, key: request.idempotency_key, request });
    void send(request);
  };

  /**
   * `/side <question>` from the main composer: a draft takes the question and the files, and sends
   * them. The main composer is free at once, and the draft owns every later outcome.
   */
  const openFromMain = (input: SideChatOpenInput, files: readonly SideChatStagedFile[] = []) => {
    const draftId = stageMainDraft(input.message, files);
    openDraft(draftId, { ...input, attachments: files.map(file => file.serverId) });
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

  /** The failed question of draft `draftId`, or null while it is on its way or unsent. */
  const failedOpening = (draftId: string) => {
    const opening = findSideDraft(store.getSnapshot().context.side, draftId)?.opening;
    return opening && opening.error !== null ? opening : null;
  };

  /** Re-sends a failed question: the same key and the same payload. */
  const retry = (draftId: string) => {
    const opening = failedOpening(draftId);
    if (!opening) return;
    store.trigger.sideDraftRetried({ key: opening.key });
    void send(opening.request);
  };

  /** Puts a failed question back in the composer: the next send is a new request. */
  const edit = (draftId: string) => {
    const opening = failedOpening(draftId);
    if (opening) store.trigger.sideDraftQuestionReturned({ key: opening.key });
  };

  /** Discards a draft. One on its way stays: its request may still open the side chat. */
  const discard = (draftId: string, openIds: readonly string[]) => {
    const draft = findSideDraft(store.getSnapshot().context.side, draftId);
    if (draft && sideDraftSending(draft)) return;
    store.trigger.sideDraftDiscarded({ draftId, openIds });
  };

  return { openDraft, openFromMain, retry, edit, discard };
}
