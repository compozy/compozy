import type { ToolMetadata } from "@compozy/client-core";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_tools";
// Tool visual hierarchy (ADR-009): a tool row communicates exactly two axes —
// status (live / settled / absorbed failure / stopped / turn-ending failure /
// empty) and kind (command / edit / read / search / web / agent / other).
// Status is motion, ink, or a trailing glyph; kind is the left glyph from the
// production icon map. Danger is reserved for a failure that ended the turn;
// a failure the agent absorbed reads as information in the settled ink. This
// module owns the mapping and the accessible words; palette fidelity is owned
// by the artboards and Storybook capture, never by a unit test.

import { resolveToolDisplay, toolDisplaySentence } from "./tool-display";
import { resolveRegisteredToolName } from "./tool-labels";

export type SessionToolVisualStatus =
  | "declined"
  | "timed_out"
  | "live"
  | "settled"
  | "absorbed"
  | "stopped"
  | "failed"
  | "empty";

export type SessionToolKind = "command" | "edit" | "read" | "search" | "web" | "agent" | "other";

export interface SessionToolVisualState {
  status: SessionToolVisualStatus;
  kind: SessionToolKind;
  /** Accessible status word; motion and glyphs never carry state alone. */
  statusLabel: string;
}

export interface SessionToolVisualInput extends ToolMetadata {
  /** The transcript lifecycle of the call. */
  status: "running" | "settled" | "interrupted";
  /** The runtime reported the call itself as an error. */
  isError?: boolean;
  /** The settled result carries an error channel (stderr/error/failure-shaped output). */
  resultFailed?: boolean;
  /** The settled result carries no output at all. */
  resultEmpty?: boolean;
  /** The owning turn ended in a turn-level failure; only then a failed call earns danger. */
  turnFailed?: boolean;
}

const STATUS_LABEL = (locale: Locale): Record<SessionToolVisualStatus, string> => ({
  declined: m.transcript_tools_declined({}, { locale }),
  timed_out: m.transcript_tools_timed_out({}, { locale }),
  get live() {
    return m.transcript_tools_running({}, { locale });
  },
  get settled() {
    return m.transcript_tools_done({}, { locale });
  },
  get absorbed() {
    return m.transcript_tools_failed_turn_continued({}, { locale });
  },
  get stopped() {
    return m.transcript_tools_stopped({}, { locale });
  },
  get failed() {
    return m.transcript_tools_failed({}, { locale });
  },
  get empty() {
    return m.transcript_tools_empty({}, { locale });
  },
});

const COMMAND_TOOLS = new Set(["Bash"]);
const EDIT_TOOLS = new Set(["Edit", "Write", "NotebookEdit"]);
const READ_TOOLS = new Set(["Read"]);
const SEARCH_TOOLS = new Set(["Grep", "Glob"]);
const WEB_TOOLS = new Set(["WebFetch", "WebSearch"]);
const AGENT_TOOLS = new Set(["Task", "Agent"]);

export function toolVisualKind(toolName: string): SessionToolKind {
  const name = resolveRegisteredToolName(toolName);
  if (COMMAND_TOOLS.has(name)) return "command";
  if (EDIT_TOOLS.has(name)) return "edit";
  if (READ_TOOLS.has(name)) return "read";
  if (SEARCH_TOOLS.has(name)) return "search";
  if (WEB_TOOLS.has(name)) return "web";
  if (AGENT_TOOLS.has(name)) return "agent";
  return "other";
}

export function toolVisualStatus(input: SessionToolVisualInput): SessionToolVisualStatus {
  if (input.toolOutcome === "declined" || input.toolOutcome === "timed_out")
    return input.toolOutcome;
  if (input.toolOutcome === "canceled") return "stopped";
  if (input.toolOutcome === "failed") return input.turnFailed ? "failed" : "absorbed";
  if (input.toolOutcome === "completed" || input.toolOutcome === "success") {
    return input.resultEmpty ? "empty" : "settled";
  }
  if (input.status === "running") return "live";
  if (input.status === "interrupted") return "stopped";
  if (input.isError || input.resultFailed) {
    return input.turnFailed ? "failed" : "absorbed";
  }
  return input.resultEmpty ? "empty" : "settled";
}

export function toolVisualState(
  toolName: string,
  input: SessionToolVisualInput,
  locale: Locale = getLocale()
): SessionToolVisualState {
  const status = toolVisualStatus(input);
  return {
    status,
    kind: resolveToolDisplay({ ...input, toolName }, "past", locale).kind,
    statusLabel: STATUS_LABEL(locale)[status],
  };
}

/** The live row sentence: verb from the kind, preview from the production summary extractor. */
export interface SessionLiveToolLabel {
  verb: string;
  preview: string | null;
  /** Full accessible sentence ("Running go test ./..."). */
  text: string;
}

/** The live sentence: the same verb and object the settled row shows, in the active tense. */
export function liveToolLabel(
  toolName: string,
  args: Record<string, unknown> = {},
  title?: string,
  locale: Locale = getLocale(),
  metadata: ToolMetadata = {}
): SessionLiveToolLabel {
  const display = resolveToolDisplay(
    { ...metadata, toolName, args, ...(title ? { toolTitle: title } : {}) },
    "active",
    locale
  );
  const preview = display.target ?? null;
  return { verb: display.verb, preview, text: toolDisplaySentence(display) };
}

/** The parallel row sentence: one honest count, never one row per call. */
export function parallelToolLabel(count: number, locale: Locale = getLocale()): string {
  return m.transcript_tools_running_count_tools({ count }, { locale });
}
