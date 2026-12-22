import { isSuspended, toComputerApiError } from "@/data/api-error";
import type { QueuedInput, SessionRef, SessionsApi } from "@/data/sessions";

import type { QueuedPrompt } from "./queued-prompts";
import {
  refusalRest,
  sendFeedback,
  type FeedbackLead,
  type FeedbackRest,
  type SendFeedback,
} from "./send-feedback";

export interface QueueActionsDeps {
  api: Pick<SessionsApi, "replaceQueued" | "steerQueued" | "removeQueued">;
  ref: SessionRef;
  createId(): string;
  onChange(): void;
  onFeedback(feedback: SendFeedback | null): void;
  /** The queue of the computer changed, so the store reads it again. */
  onAccepted(): void;
}

/** What happened to an edit. "gone" means that the message left the queue before it arrived. */
export type ReplaceOutcome = "saved" | "gone" | "failed";

function leftQueue(cause: unknown): boolean {
  const { status, code } = toComputerApiError(cause);
  return status === 404 || code === "entry_dispatching";
}

/** Why the queue did not change. */
function refusal(cause: unknown): FeedbackRest {
  const error = toComputerApiError(cause);
  if (error.status === 0) return "no_answer";
  if (leftQueue(cause)) return "left_queue";
  return refusalRest(error);
}

/** Edit, steer, and remove for the messages that wait in the computer's queue. */
export class QueueActions {
  /** Rows that left the screen before the computer confirmed it. */
  private readonly removed = new Set<string>();
  /** Rows with a request on its way. They keep their place without controls. */
  private readonly busy = new Set<string>();

  constructor(private readonly deps: QueueActionsDeps) {}

  view(queued: readonly QueuedPrompt[]): QueuedPrompt[] {
    return queued
      .filter(({ entryId }) => entryId === null || !this.removed.has(entryId))
      .map(prompt =>
        prompt.entryId !== null && this.busy.has(prompt.entryId)
          ? { ...prompt, actions: [] }
          : prompt
      );
  }

  /** A removed row stays hidden until the queue of the computer does not list it. */
  sync(queue: readonly QueuedInput[]) {
    const listed = new Set(queue.map(({ id }) => id));
    for (const id of this.removed) if (!listed.has(id)) this.removed.delete(id);
  }

  remove = async (entryId: string): Promise<void> => {
    this.removed.add(entryId);
    this.deps.onChange();
    try {
      await this.deps.api.removeQueued(this.deps.ref, entryId);
      this.deps.onAccepted();
    } catch (cause) {
      this.removed.delete(entryId);
      this.fail(cause, "not_removed");
    }
  };

  /** Sends the message into the turn that the user sees, and into no later one. */
  steer = async (entryId: string, text: string, expectedTurnId?: string): Promise<void> => {
    this.hold(entryId, true);
    try {
      const { api, ref } = this.deps;
      const result = await api.steerQueued(ref, entryId, text, this.identity(), {
        expectedTurnId,
      });
      this.deps.onFeedback(sendFeedback({ mode: "steer" }, result));
      this.deps.onAccepted();
    } catch (cause) {
      this.fail(cause, "not_steered");
    } finally {
      this.hold(entryId, false);
    }
  };

  /** The text stays in the field unless the outcome is "saved". */
  replace = async (entryId: string, text: string): Promise<ReplaceOutcome> => {
    this.hold(entryId, true);
    try {
      await this.deps.api.replaceQueued(this.deps.ref, entryId, text, this.identity());
      this.deps.onAccepted();
      return "saved";
    } catch (cause) {
      this.fail(cause, "not_saved");
      return leftQueue(cause) ? "gone" : "failed";
    } finally {
      this.hold(entryId, false);
    }
  };

  reset() {
    this.removed.clear();
    this.busy.clear();
  }

  private identity() {
    return { messageId: this.deps.createId(), idempotencyKey: this.deps.createId() };
  }

  private hold(entryId: string, held: boolean) {
    if (held) this.busy.add(entryId);
    else this.busy.delete(entryId);
    this.deps.onChange();
  }

  private fail(cause: unknown, lead: FeedbackLead) {
    this.deps.onChange();
    // The app went to the background. The row is back, and nothing failed for the user.
    if (isSuspended(cause)) return;
    this.deps.onFeedback({ kind: "refused", lead, rest: refusal(cause) });
    // A refused entry can be gone already.
    this.deps.onAccepted();
  }
}
