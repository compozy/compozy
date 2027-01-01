/** One recorded tool step that the check of a delivery cites. */
export interface DeliveryStep {
  id: string;
  tool: string;
  state: "done" | "failed" | "unfinished";
}

/** What a delivery still needs. A report from an older version has none of these fields. */
export interface DeliveryGap {
  gap?: string;
  nextAction?: string;
  steps: readonly DeliveryStep[];
  sessionId?: string;
  turnId?: string;
}

function text(value: unknown): string | undefined {
  return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

function stepState(status: string | undefined): DeliveryStep["state"] {
  if (status === "completed" || status === "ok") return "done";
  return status === "failed" || status === "error" ? "failed" : "unfinished";
}

function stepsOf(value: unknown): DeliveryStep[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((item, index) => {
    const raw = typeof item === "object" && item !== null ? (item as Record<string, unknown>) : {};
    const tool = text(raw.tool);
    return tool ? [{ id: String(index), tool, state: stepState(text(raw.status)) }] : [];
  });
}

/** Reads the payload defensively: a malformed field reads as absent. */
export function deliveryGap(payload: unknown): DeliveryGap {
  const raw =
    typeof payload === "object" && payload !== null ? (payload as Record<string, unknown>) : {};
  return {
    gap: text(raw.gap),
    nextAction: text(raw.next_action),
    steps: stepsOf(raw.evidence),
    sessionId: text(raw.origin_session_id),
    turnId: text(raw.turn_id),
  };
}
