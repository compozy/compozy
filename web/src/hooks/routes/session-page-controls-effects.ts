import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import type { EnqueueObject } from "@xstate/store";

import type { SessionPromptSendResult } from "@/systems/session";

import type {
  SessionPageControlsEventPayloadMap,
  SessionPageControlsState,
} from "./session-page-controls-store";

type SessionPageControlsEnqueue = EnqueueObject<
  SessionPageControlsState,
  never,
  SessionPageControlsEventPayloadMap
>;

export function enqueueBusyInput(
  execute: () => Promise<SessionPromptSendResult>,
  enqueue: SessionPageControlsEnqueue,
  requestId: number
) {
  enqueue.effect(({ trigger }) => {
    void (async () => {
      try {
        const result = await execute();
        trigger.busyInputSucceeded({ requestId, result });
      } catch (error) {
        trigger.busyInputFailed({
          requestId,
          error: normalizeError(error, m.web_core_busy_input_failed({}, { locale: getLocale() })),
        });
      }
    })();
  });
}

export function enqueueStop(
  execute: () => Promise<unknown>,
  enqueue: SessionPageControlsEnqueue,
  requestId: number,
  failureMessage: string | null
) {
  enqueue.effect(({ trigger }) => {
    void (async () => {
      try {
        const result = await execute();
        trigger.stopSucceeded({ requestId, result });
      } catch (error) {
        trigger.stopFailed({
          error: normalizeError(
            error,
            m.web_core_failed_to_stop_session({}, { locale: getLocale() })
          ),
          failureMessage,
          requestId,
        });
      }
    })();
  });
}

function normalizeError(error: unknown, fallback: string): Error {
  return error instanceof Error ? error : new Error(fallback);
}
