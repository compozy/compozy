import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import type { ComputerId } from "@/lib/computer-scope";
import {
  instancePath,
  isAgentInstanceRouteMissing,
  request,
  type AgentInstanceRef,
} from "./agent-instance-api";
import type { AgentDayCards } from "../types";

/** `null` when a computer on an older version has no day cards. */
export async function fetchAgentDayCards(
  ref: AgentInstanceRef,
  limit: number,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AgentDayCards | null> {
  try {
    return await request<AgentDayCards>(instancePath(ref, "/day-cards", { limit: String(limit) }), {
      computerId,
      signal,
      fallback: m.session_background_day_load_error({}, { locale: getLocale() }),
    });
  } catch (error) {
    if (isAgentInstanceRouteMissing(error)) return null;
    throw error;
  }
}
