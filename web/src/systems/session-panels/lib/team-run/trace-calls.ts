/** The recorded calls of a turn in the shape of the trace charts. */
import type { TraceCall, TraceCallKind } from "@compozy/ui";
import type { Locale } from "@compozy/i18n";

// Deep import: the session barrel reaches this system through the window.
import { resolveToolDisplay, toolDisplaySentence } from "@/systems/session/lib/tool-display";

import type { SessionTraceCall, SessionTraceTurn } from "../session-trace";

const CALL_KIND: Readonly<Record<string, TraceCallKind>> = {
  read: "read",
  search: "search",
  edit: "edit",
  write: "edit",
  delete: "edit",
  move: "edit",
  run: "run",
  fetch: "web",
};

/** Tools that send a text to another member or session. */
const MESSAGE_TOOL = /swarm__(?:post|done)$|__session_prompt$/u;

function traceCall(call: SessionTraceCall, locale: Locale): TraceCall {
  const display = resolveToolDisplay(
    { toolName: call.tool, toolCategory: call.kind, toolTarget: call.target },
    call.status === "running" ? "active" : "past",
    locale
  );
  return {
    id: call.id,
    kind: MESSAGE_TOOL.test(call.tool) ? "message" : (CALL_KIND[call.kind] ?? "other"),
    label: toolDisplaySentence(display),
    tool: call.tool,
    state: call.status,
    start: Date.parse(call.started_at),
    end: call.ended_at ? Date.parse(call.ended_at) : null,
    error: call.error,
  };
}

export function traceCalls(turn: SessionTraceTurn, locale: Locale): readonly TraceCall[] {
  return turn.calls.map(call => traceCall(call, locale));
}
