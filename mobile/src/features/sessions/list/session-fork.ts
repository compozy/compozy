import * as Crypto from "expo-crypto";

import { toComputerApiError } from "@/data/api-error";
import type { SessionRef, SessionsApi } from "@/data/sessions";

import { sessionKey } from "./session-threads";

/** A fork without an answer keeps its key, so the next try does not make a second session. */
const openKeys = new Map<string, string>();
const running = new Set<string>();

export interface ForkOptions {
  /** Forks from one message ("Fork from here"). Without it, the fork has the whole conversation. */
  messageId?: string;
}

/** Forks a session. Null while the same fork already runs. */
export async function forkSession(
  api: SessionsApi,
  ref: SessionRef,
  { messageId }: ForkOptions = {}
): Promise<SessionRef | null> {
  const point = `${sessionKey(ref)}:${messageId ?? ""}`;
  if (running.has(point)) return null;
  running.add(point);
  const idempotencyKey = openKeys.get(point) ?? Crypto.randomUUID();
  openKeys.set(point, idempotencyKey);
  try {
    const fork = await api.fork(ref, { ...(messageId ? { messageId } : {}), idempotencyKey });
    openKeys.delete(point);
    return fork;
  } catch (cause) {
    if (toComputerApiError(cause).status > 0) openKeys.delete(point);
    throw cause;
  } finally {
    running.delete(point);
  }
}
