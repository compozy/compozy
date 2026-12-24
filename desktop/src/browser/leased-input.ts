import type { WebContents } from "electron";

import { hasKeyboard, type InputLease } from "./input-lease";

type Send = () => Promise<unknown>;

const typed = /^Input\.(dispatchKeyEvent|insertText|imeSetComposition)$/u;

interface AgentInput {
  method: string;
  params: Record<string, unknown> | undefined;
  /** The lease of the current action. It stays until the daemon ends the action. */
  lease: InputLease | undefined;
  /** Ends a key in a page that does not have the keyboard. */
  releaseKey: (key: unknown) => void;
}

/** Ends a press. Chromium would send a key of the debugger to the field of the operator. */
export function sendRelease(
  guest: WebContents,
  { params, releaseKey }: Pick<AgentInput, "params" | "releaseKey">,
  send: Send
): Promise<unknown> {
  if (params?.type !== "keyUp" || hasKeyboard(guest)) return send();
  releaseKey(params.key);
  return Promise.resolve({});
}

/** Sends one input command of an agent, but no key or text while the operator has the keyboard. */
export function sendLeased(guest: WebContents, input: AgentInput, send: Send): Promise<unknown> {
  const { method, params, lease } = input;
  if (params?.type === "keyUp" || params?.type === "mouseReleased") {
    // The app ended each press when the operator started to type.
    if (lease && !lease.active) return Promise.resolve({});
    return sendRelease(guest, input, send);
  }
  const permitted = typed.test(method) ? lease?.holdsKeyboard() : !lease || lease.active;
  if (!permitted) return Promise.reject(new Error("The operator has the keyboard."));
  return send();
}
