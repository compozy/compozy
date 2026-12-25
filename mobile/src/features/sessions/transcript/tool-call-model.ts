import {
  alignLines,
  deriveToolRowStatus,
  fileDiffStatForTool,
  hasToolInput,
  resolveToolResult,
  splitLines,
  type AlignedDiffLine,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";

import type { TranscriptMessagePart } from "@/data/sessions";

import { describeTool, type ToolDescription } from "./tool-description";
import { isVisibleTerminal, toolArguments, toolIdentity } from "./tool-identity";
import { asRecord, textOf, type UnknownRecord } from "./values";

/** How the turn of a call stands. A call without a result means something else in each one. */
export type TurnPhase = "live" | "settled" | "stopped";

export type ToolCallState =
  | "running"
  | "done"
  | "failed"
  | "declined"
  | "timed-out"
  | "canceled"
  /** The turn stopped before the call had a result. */
  | "stopped";

export interface ToolEdit {
  path: string;
  before: string;
  after: string;
  additions: number;
  deletions: number;
  /** The call does not say what it changed, so the counts and the text are absent. */
  partial?: true;
}

/** One tool call as the transcript shows it: a line, and the detail behind it. */
export interface ToolCallView extends Pick<ToolDescription, "kind" | "target" | "targetKind"> {
  id: string;
  /** The registered name, for the summary of a group. */
  name: string;
  /** The verb in the tense of the state and in the language of the app: "Running", "Ran". */
  title: string;
  description: ToolDescription;
  category: string;
  state: ToolCallState;
  /** The full command, when the call is one. */
  command: string | null;
  /** The input as JSON, when nothing else shows it. */
  input: string | null;
  edit: ToolEdit | null;
  output: string | null;
  errorOutput: string | null;
  /** The computer stored only the start of the output. */
  outputCut: boolean;
  error: string | null;
  exitCode: number | null;
  /** CompozyOS read its own files to prepare the turn. */
  internal: boolean;
  /** A terminal that the agent opened for the user to see. */
  visibleTerminal: boolean;
  /** Who allowed the call, when the transcript has the record. */
  approval: string | null;
  /** Calls that a subagent made inside this call. */
  children: readonly ToolCallView[];
}

const OUTCOME_STATE: Readonly<Record<string, ToolCallState>> = {
  completed: "done",
  success: "done",
  failed: "failed",
  declined: "declined",
  timed_out: "timed-out",
  canceled: "canceled",
};
const INTERRUPTED = new Set(["interrupted", "cancelled", "canceled"]);

/** Tools whose failure names the attempt: "Tried to delegate a subagent". */
const NAMES_ATTEMPT = /^compozy__(?:subagent_|session_prompt$)/u;

export function isInterrupted(state: string | undefined): boolean {
  return INTERRUPTED.has(state ?? "");
}

function callState(
  part: TranscriptMessagePart,
  input: UnknownRecord,
  phase: TurnPhase
): ToolCallState {
  const outcome = part.toolOutcome && OUTCOME_STATE[part.toolOutcome];
  if (outcome) return outcome;
  if (isInterrupted(part.state)) return "stopped";
  const received = part.state === "output-available" || part.state === "output-error";
  if (!received && part.output == null && phase === "stopped") return "stopped";
  const { status } = deriveToolRowStatus({
    toolError: part.state === "output-error",
    toolResult: resolveToolResult(part.output),
    hasInput: hasToolInput(input),
    turnSettled: phase !== "live",
    resultReceived: part.state === "output-available",
  });
  if (status === "pending" || status === "running") return "running";
  return status === "failed" ? "failed" : "done";
}

function titleOf(
  name: string,
  state: ToolCallState,
  { verb }: ToolDescription,
  locale: Locale
): string {
  if (state === "running") return verb.active({}, { locale });
  if (state === "declined" || state === "timed-out") return verb.declined({}, { locale });
  const tried = state === "failed" && NAMES_ATTEMPT.test(name) ? verb.tried : undefined;
  return (tried ?? verb.past)({}, { locale });
}

/** Some coding agents report the write of a file as an edit. The input says which one it is. */
function editOf(name: string, input: UnknownRecord): ToolEdit | null {
  const text = (field: string) => (typeof input[field] === "string" ? input[field] : null);
  const before = text("old_string");
  const after = text("new_string");
  const content = text("content");
  const replaces = name === "Edit" && (before !== null || after !== null);
  const writes = !replaces && content !== null;
  const stat = fileDiffStatForTool(name === "Edit" && writes ? "Write" : name, input);
  if (!stat) return null;
  if (writes) return { ...stat, before: "", after: content };
  if (replaces) return { ...stat, before: before ?? "", after: after ?? "" };
  return { ...stat, before: "", after: "", partial: true };
}

function exitCodeOf(output: unknown): number | null {
  const record = asRecord(output);
  const raw = asRecord(record.rawOutput ?? record.raw_output);
  const code = record.exit_code ?? record.exitCode ?? raw.exit_code ?? raw.exitCode;
  return typeof code === "number" ? code : null;
}

function readCall(part: TranscriptMessagePart, phase: TurnPhase, locale: Locale): ToolCallView {
  const name = toolIdentity(part);
  const input = toolArguments(part);
  const description = describeTool(part, name, input);
  const state = callState(part, input, phase);
  const result = resolveToolResult(part.output);
  const command = textOf(input.command) ?? textOf(input.cmd) ?? textOf(input.CommandLine);
  const edit = editOf(name, input);
  const { kind, target, targetKind } = description;
  return {
    id: part.toolCallId || part.id || name,
    name,
    title: titleOf(name, state, description, locale),
    description,
    kind,
    target,
    targetKind,
    category: part.toolCategory ?? "",
    state,
    command,
    input:
      command || (edit && !edit.partial) || !hasToolInput(input)
        ? null
        : JSON.stringify(input, null, 2),
    edit,
    output: textOf(result?.preview) ?? textOf(result?.content) ?? textOf(result?.stdout),
    errorOutput: textOf(result?.stderr),
    outputCut: result?.truncated ?? false,
    error: textOf(part.errorText) ?? textOf(result?.error),
    exitCode: exitCodeOf(part.output),
    internal: part.toolVisibility === "internal" && part.toolCategory === "read",
    visibleTerminal: isVisibleTerminal(name),
    approval: null,
    children: [],
  };
}

interface KeptCall {
  phase: TurnPhase;
  locale: Locale;
  call: ToolCallView;
}

const callsByPart = new WeakMap<TranscriptMessagePart, KeptCall>();

/** Reads one tool part. The result is kept, because a streamed token repeats every call before it. */
export function toolCallView(
  part: TranscriptMessagePart,
  phase: TurnPhase,
  locale: Locale
): ToolCallView {
  const kept = callsByPart.get(part);
  if (kept?.phase === phase && kept.locale === locale) return kept.call;
  const call = readCall(part, phase, locale);
  callsByPart.set(part, { phase, locale, call });
  return call;
}

/** The call changed its file. A failed or stopped edit changed nothing. */
export function changedFile(call: ToolCallView): ToolEdit | null {
  return call.state === "done" ? call.edit : null;
}

/** The lines of an edit, for the diff that the user opens. */
export function editLines(edit: ToolEdit): AlignedDiffLine[] {
  return alignLines(splitLines(edit.before), splitLines(edit.after));
}
