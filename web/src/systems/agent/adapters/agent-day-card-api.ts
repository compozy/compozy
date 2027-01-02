import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import type { OperationResponse } from "@/lib/api-contract";
import type { ComputerId } from "@/lib/computer-scope";
import {
  instancePath,
  isAgentInstanceRouteMissing,
  request,
  type AgentInstanceRef,
} from "./agent-instance-api";
import type { AgentDayCard } from "../types";

type DayCards = OperationResponse<"listAgentInstanceDayCards", 200>;

/** The newest day first. `null` when a computer on an older version has no day cards. */
export async function fetchAgentDayCards(
  ref: AgentInstanceRef,
  limit: number,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<readonly AgentDayCard[] | null> {
  try {
    const { day_cards } = await request<DayCards>(
      instancePath(ref, "/day-cards", { limit: String(limit) }),
      {
        computerId,
        signal,
        fallback: m.session_background_day_load_error({}, { locale: getLocale() }),
      }
    );
    return day_cards;
  } catch (error) {
    if (isAgentInstanceRouteMissing(error)) return null;
    throw error;
  }
}
