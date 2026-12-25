import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
import { AssistantChatTransport } from "@assistant-ui/react-ai-sdk";
import type { UIMessage } from "ai";

import { GoalCommandFailure, GOAL_FAILURE_HEADER } from "./session-goal-chat-transport";
import { SessionApiError } from "../adapters/session-api-errors";
import { parseSessionPromptRefusal, SESSION_REBIND_TIMEOUT_CODE } from "./session-prompt-refusal";

import { createClientId } from "@/lib/client-id";
import type { SessionPromptRuntimeSnapshot } from "../contexts/session-prompt-runtime-context-value";
import { attachmentsFromPromptMessageParts } from "./attachment-kinds";
import type { SessionPromptRequest } from "../types";

interface SessionPromptChatTransportOptions {
  api: string;
  fetch: typeof globalThis.fetch;
  getBrowserAnnotations?: (messageId: string) => SessionPromptRequest["browser_annotations"];
  getRuntimeSnapshot?: () => SessionPromptRuntimeSnapshot | null;
  idempotencyKeys?: Map<string, string>;
  onPromptPrepared?: (request: {
    body: SessionPromptRequestBody;
    messages: readonly UIMessage[];
  }) => void;
  prepareUserMessage?: (message: UIMessage) => UIMessage;
  preparedUserMessages?: Map<string, UIMessage>;
}

export type SessionPromptRequestBody = Omit<SessionPromptRequest, "messages"> & {
  messages: UIMessage[];
};

function latestUserMessage(messages: readonly UIMessage[]): UIMessage {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index];
    if (message?.role === "user" && message.id.trim().length > 0) {
      return message;
    }
  }
  throw new Error("A session prompt requires a user message with a durable id");
}

/**
 * Owns the browser-side prompt identity boundary. The assistant runtime creates
 * the optimistic user message; its ID is the durable message_id. This transport
 * mints one idempotency key and one prepared body per submission and reuses both
 * when the same message is retried.
 */
export function createSessionPromptChatTransport(
  {
    api,
    fetch,
    getBrowserAnnotations,
    getRuntimeSnapshot,
    idempotencyKeys = new Map<string, string>(),
    onPromptPrepared,
    prepareUserMessage,
    preparedUserMessages = new Map<string, UIMessage>(),
  }: SessionPromptChatTransportOptions,
  locale: Locale = getLocale()
): AssistantChatTransport<UIMessage> {
  return new AssistantChatTransport<UIMessage>({
    api,
    fetch: async (input, init) => {
      const response = await fetch(input, init);
      if (response.ok) return response;
      if (response.headers.get(GOAL_FAILURE_HEADER) === "1") {
        throw new GoalCommandFailure(await response.text());
      }
      const { reason, rebindTimeout } = parseSessionPromptRefusal(
        response.status,
        await response.text(),
        locale
      );
      if (rebindTimeout) {
        throw new SessionApiError(
          reason ??
            m.transcript_status_the_provider_session_took_too_long_to_reload({}, { locale }),
          response.status,
          undefined,
          { code: SESSION_REBIND_TIMEOUT_CODE }
        );
      }
      // The AI SDK renders other non-2xx response text directly as its error message.
      return new Response(
        reason ?? m.transcript_status_couldnt_send_the_message_your_draft_was_kept({}, { locale }),
        {
          status: response.status,
          statusText: response.statusText,
          headers: { "content-type": "text/plain" },
        }
      );
    },
    prepareSendMessagesRequest: ({ messages }) => {
      const raw = latestUserMessage(messages);
      const message = preparedUserMessages.get(raw.id) ?? prepareUserMessage?.(raw) ?? raw;
      preparedUserMessages.set(message.id, message);
      const messageId = message.id;
      const idempotencyKey = idempotencyKeys.get(messageId) ?? createClientId();
      idempotencyKeys.set(messageId, idempotencyKey);
      const runtime = getRuntimeSnapshot?.() ?? null;
      const attachments = attachmentsFromPromptMessageParts(message.parts);
      const annotations = getBrowserAnnotations?.(messageId);
      const body: SessionPromptRequestBody = {
        idempotency_key: idempotencyKey,
        message_id: messageId,
        messages: [message],
        ...(annotations?.length ? { browser_annotations: annotations } : {}),
        ...(attachments.length > 0 ? { attachments } : {}),
        ...(runtime ? { runtime } : {}),
      };
      onPromptPrepared?.({ body, messages: [message] });
      return { body };
    },
  });
}

export function completeWhenResponseBodySettles(
  response: Response,
  onComplete: () => void
): Response {
  if (response.body === null) {
    onComplete();
    return response;
  }

  const reader = response.body.getReader();
  let completed = false;
  const complete = () => {
    if (completed) return;
    completed = true;
    onComplete();
  };
  const body = new ReadableStream<Uint8Array>({
    async pull(controller) {
      try {
        const chunk = await reader.read();
        if (chunk.done) {
          complete();
          controller.close();
          return;
        }
        controller.enqueue(chunk.value);
      } catch (error) {
        complete();
        controller.error(error);
      }
    },
    async cancel(reason) {
      try {
        await reader.cancel(reason);
      } finally {
        complete();
      }
    },
  });
  return new Response(body, {
    headers: response.headers,
    status: response.status,
    statusText: response.statusText,
  });
}
