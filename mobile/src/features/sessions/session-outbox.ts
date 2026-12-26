import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef, SessionsApi } from "@/data/sessions";

import { joinText } from "./composer/composer-store";
import { createDraftStorage } from "./composer/draft-storage";
import { pendingStartPrompt } from "./new-session/start-attempt";
import { PromptOutbox } from "./prompt-outbox";

export interface SessionOutboxDeps {
  api: SessionsApi;
  /** The encrypted store of the drafts. */
  storage: KeyValueStore;
  createId(): string;
  discardImage(uri: string): void;
}

const outboxes = new WeakMap<SessionsApi, Map<string, PromptOutbox>>();

/**
 * The outbox of one session. It lives longer than the screen, so a prompt that is not on the
 * computer stays when the user leaves, and its retry keeps its identity (US-014.EC-1).
 */
export function sessionOutbox(ref: SessionRef, deps: SessionOutboxDeps): PromptOutbox {
  const { api, storage, createId, discardImage } = deps;
  const known = outboxes.get(api) ?? new Map<string, PromptOutbox>();
  outboxes.set(api, known);
  const key = `${ref.computerId}:${ref.sessionId}`;
  const open = known.get(key);
  const recovery = pendingStartPrompt(storage, ref);
  if (open) {
    if (recovery) open.recover(recovery);
    return open;
  }

  const unsent = createDraftStorage(storage, ref, "unsent");
  const text = unsent.read();
  if (text) {
    // The app ended before the computer accepted these prompts, so the user decides again.
    const draft = createDraftStorage(storage, ref);
    draft.write(joinText(text, draft.read()));
    unsent.write("");
  }
  const outbox = new PromptOutbox({
    deliver: send => api.sendPrompt(ref, send),
    createId,
    discardImage,
    unsent,
  });
  if (recovery) outbox.recover(recovery);
  known.set(key, outbox);
  return outbox;
}

/** Sign-out: no prompt of this account stays in memory. */
export function forgetOutboxes(api: SessionsApi): void {
  outboxes.get(api)?.forEach(outbox => outbox.dispose());
  outboxes.delete(api);
}
