import { createStoreLogic } from "@xstate/store";

import type { SurfaceActionEvent } from "./official-surface";
import type { SurfaceActionSubmission } from "@/systems/session/adapters/surface-action-api";

/**
 * What the card says about the action it last dispatched.
 *
 * `pending` and `queued` describe a submission in flight or waiting in the
 * session queue; `accepted` is a receipt, never an optimistic success.
 */
export type SurfaceActionState =
  | { kind: "idle" }
  | { kind: "pending"; name: string }
  | { kind: "queued"; name: string; queueEntryId: string; position: number }
  | { kind: "accepted"; name: string }
  | { kind: "expired"; name: string }
  | { kind: "error"; name: string; message: string };

interface SurfaceActionContext {
  action: SurfaceActionState;
  /** The submission in flight, kept so a retry replays the same identity. */
  submission: SurfaceActionSubmission | null;
  /** The signature the retained submission belongs to. */
  signature: string | null;
}

type SurfaceActionEvents = {
  /** A submission left the card; the identity is retained until its outcome. */
  actionDispatched: { name: string; signature: string; submission: SurfaceActionSubmission };
  /** The daemon accepted or queued the action. */
  actionAccepted: { name: string; queueEntryId: string | null; position: number | null };
  /** The surface changed, so the retained identity can never succeed. */
  actionExpired: { name: string };
  /** The submission failed and its outcome is unknown. */
  actionFailed: { name: string; message: string; queueEntryId?: string | null };
  /** The card returns to its resting state, for the cancelled queue entry. */
  actionReset: { queueEntryId: string };
};

/**
 * The surface action lifecycle.
 *
 * The card owns no interaction state of its own: the submission, its
 * retained identity, and the feedback the operator reads all live here. A
 * failed submission keeps its identity, so an explicit retry replays the same
 * idempotency key instead of letting the daemon admit the action twice.
 */
export const surfaceActionLogic = createStoreLogic<SurfaceActionContext, SurfaceActionEvents>({
  context: { action: { kind: "idle" }, signature: null, submission: null },
  on: {
    actionDispatched: (_context, event) => ({
      action: { kind: "pending", name: event.name },
      signature: event.signature,
      submission: event.submission,
    }),
    actionAccepted: (_context, event) => ({
      action: event.queueEntryId
        ? {
            kind: "queued",
            name: event.name,
            queueEntryId: event.queueEntryId,
            position: event.position ?? 1,
          }
        : { kind: "accepted", name: event.name },
      // The outcome is known, so the identity is released.
      signature: null,
      submission: null,
    }),
    actionExpired: (_context, event) => ({
      action: { kind: "expired", name: event.name },
      signature: null,
      submission: null,
    }),
    actionFailed: (context, event) => {
      // A cancellation failure belongs to the queue entry it cancelled. A newer
      // action owns the store now, so that failure must not replace the newer
      // action's state with an error it never had.
      if (
        event.queueEntryId !== undefined &&
        event.queueEntryId !== null &&
        (context.action.kind !== "queued" || context.action.queueEntryId !== event.queueEntryId)
      ) {
        return undefined;
      }
      return {
        // The submission keeps its identity: an unknown outcome is retried with
        // the same key, timestamp, and revision.
        action: { kind: "error", name: event.name, message: event.message },
        signature: context.signature,
        submission: context.submission,
      };
    },
    actionReset: (context, event) => {
      // The reset belongs to the cancelled queue entry. A newer action owns
      // the store now, so its retained identity must survive: a later retry of
      // that action replays its own key instead of a new one.
      if (context.action.kind !== "queued" || context.action.queueEntryId !== event.queueEntryId) {
        return undefined;
      }
      return {
        action: { kind: "idle" },
        signature: null,
        submission: null,
      };
    },
  },
});

export type SurfaceActionStore = ReturnType<typeof surfaceActionLogic.createStore>;

/**
 * The signature that tells one action from another. A retry of the same
 * action keeps the signature, so it replays the retained submission.
 */
export function surfaceActionSignature(event: SurfaceActionEvent, revision: number): string {
  return JSON.stringify([
    event.name,
    event.componentId,
    event.context,
    event.userMessage ?? null,
    revision,
  ]);
}
