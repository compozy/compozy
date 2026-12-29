import {
  deriveToolRowStatus,
  fileDiffStatForTool,
  hasToolInput,
  toolResultIsEmpty,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";
import type { ToolCallStatus } from "@compozy/ui";
import { browserStepDisplay, browserStepHost, browserToolStep } from "./browser-tool-step";
import { messagingPreview, messagingToolSummary } from "./messaging-tool";
import { resolveToolDisplay, type ToolDisplay } from "./tool-display";
import { getToolLabel, getToolSettledLabel, toolHeadingName } from "./tool-labels";
import { toolIdentity, toolArguments } from "./tool-identity";
import { resolveRowStatus } from "./tool-row-status";
import { isToolBodyField } from "./tool-matched-field";
import type { UIMessage } from "../types";

/** These renderers provide their own frame and scrollable output. */
const FRAMED_BODY_TOOLS = new Set(["Edit", "Write", "Bash"]);

/** Tools with specialized expanded renderers own input+output — no card-level JSON. */
const SPECIALIZED_TOOLS = new Set(["Bash", "Read", "Write", "Edit", "Grep", "Glob", "TodoWrite"]);

/** Serializes original tool identity, title, input, and output for detail copying. */
export function formatToolPayload(message: UIMessage): string {
  try {
    return JSON.stringify(
      {
        tool: message.toolName,
        ...(message.toolTitle ? { title: message.toolTitle } : {}),
        input: message.toolInput ?? {},
        output: message.toolResult ?? null,
        error: message.toolError === true,
      },
      null,
      2
    );
  } catch {
    return String(message.toolName ?? "tool");
  }
}

// The verb keeps its tense on failure — "Ran", never "Failed to run"; the ×
// glyph and exit badge carry the failure. Only a family whose copy
// names the attempt ("Tried to …", subagent tools) differs.
function rowDisplay(message: UIMessage, status: ToolCallStatus, locale: Locale): ToolDisplay {
  const live = status === "pending" || status === "running";
  const display = resolveToolDisplay(
    {
      ...message,
      toolName: message.toolName ?? "tool",
      ...(message.toolTitle ? { toolTitle: message.toolTitle } : {}),
      ...(message.toolInput ? { args: message.toolInput } : {}),
    },
    live ? "active" : "past",
    locale
  );
  if (
    message.toolPresentation?.source === "descriptor" ||
    (status !== "failed" && status !== "absorbed")
  )
    return display;
  const registryTool = toolIdentity(message);
  const tried = getToolSettledLabel(registryTool, true, locale);
  return tried === getToolLabel(registryTool, "past", locale)
    ? display
    : { ...display, verb: tried };
}

function failureText(message: UIMessage, locale: Locale): string {
  const error = message.toolResult?.error;
  if (typeof error === "string" && error.trim().length > 0) return error;
  const stderr = message.toolResult?.stderr;
  if (typeof stderr === "string" && stderr.trim().length > 0) return stderr;
  return m.transcript_cards_tool_call_failed({}, { locale });
}

export function diffStatLabel(additions: number, deletions: number, locale: Locale): string {
  return `${additions} ${additions === 1 ? m.transcript_cards_addition({}, { locale }) : m.transcript_cards_additions({}, { locale })}, ${deletions} ${deletions === 1 ? m.transcript_cards_deletion({}, { locale }) : m.transcript_cards_deletions({}, { locale })}`;
}

function hasExtraReadInput(args: Record<string, unknown> | undefined): boolean {
  if (!args) return false;
  return Object.entries(args).some(
    ([key, value]) =>
      key !== "file_path" &&
      key !== "filePath" &&
      key !== "path" &&
      key !== "Path" &&
      key !== "AbsolutePath" &&
      value !== undefined &&
      value !== null &&
      value !== ""
  );
}

/** Derives compact row presentation while retaining the complete inspection payload. */
export function toolCallPresentation({
  locale,
  message,
  turnSettled,
  interrupted,
  turnFailed,
  revealOpen,
  revealField,
}: {
  message: UIMessage;
  turnSettled: boolean;
  interrupted: boolean;
  turnFailed: boolean;
  revealOpen: boolean;
  revealField?: string;
  locale: Locale;
}) {
  const registryTool = toolIdentity(message);
  const args = toolArguments(message.toolInput);
  const messaging = messagingToolSummary(
    { ...message, toolName: registryTool, toolInput: args },
    locale
  );
  const derived = deriveToolRowStatus({
    toolError: message.toolError || Boolean(messaging?.failure),
    toolResult: message.toolResult,
    details: message.details,
    resultReceived: message.role === "tool_result",
    hasInput: hasToolInput(message.toolInput),
    turnSettled,
  });
  const status = resolveRowStatus({
    outcome: message.toolOutcome,
    interrupted,
    turnFailed,
    derivedStatus: derived.status,
    hasMessagingState: Boolean(messaging?.state),
  });
  const browserStep = browserToolStep(message);
  const row = rowDisplay(message, status, locale);
  const page =
    browserStep && status !== "declined" && status !== "timed_out"
      ? browserStepDisplay(
          registryTool,
          args,
          browserStep.title || browserStep.url,
          status === "pending" || status === "running" ? "active" : "past",
          locale
        )
      : null;
  const base: ToolDisplay = page ? { ...row, ...page } : row;
  const failed = status === "failed" || status === "absorbed";
  const display: ToolDisplay =
    messaging &&
    !failed &&
    !message.toolTarget &&
    message.toolPresentation?.source !== "descriptor" &&
    status !== "declined" &&
    status !== "timed_out"
      ? {
          ...base,
          verb: messaging.verb ?? base.verb,
          target: messagingPreview(messaging),
          fullTarget: messaging.subject || messaging.state,
          targetKind: "text",
        }
      : base;
  const preview = display.target ?? (failed ? messaging?.subject : undefined);
  const previewTitle = display.fullTarget ?? preview;
  const previewVariant: "chip" | "text" = display.targetKind === "text" ? "text" : "chip";
  const hasOutput = message.details
    ? message.details.outcome === "content"
    : !toolResultIsEmpty(message.toolResult);
  const isSpecialized = SPECIALIZED_TOOLS.has(registryTool);
  const showArtifactResult = message.toolResult?.truncated === true;
  const bodyVariant: "card" | "plain" =
    FRAMED_BODY_TOOLS.has(registryTool) && !showArtifactResult ? "plain" : "card";
  const showsCommandError =
    registryTool === "Bash" &&
    !showArtifactResult &&
    !messaging &&
    (message.toolResult?.error?.trim() || message.toolResult?.stderr?.trim());
  const errorMessage =
    failed && !showsCommandError ? (messaging?.failure ?? failureText(message, locale)) : undefined;
  // The word that carries a state the glyph does not: "failed" beside the
  // subtle × of an absorbed failure, "stopped" on the call the operator cut.
  const stateWord =
    status === "absorbed"
      ? m.transcript_cards_failed_state({}, { locale })
      : status === "stopped"
        ? m.transcript_cards_stopped_state({}, { locale })
        : null;
  const diffStat =
    status === "success" && (message.toolInput || message.details)
      ? fileDiffStatForTool(registryTool, toolArguments(message.toolInput), message.details)
      : null;
  // A find jump names the field it matched: that payload renders in full beside
  // the tool's own display, so the searched text is on screen (not only the
  // specialized summary of it). Title/name matches open the original title below.
  const matchedField = revealOpen && isToolBodyField(revealField) ? revealField : null;
  const titleDetail =
    revealField === "tool_name" ? message.toolName : (message.toolTitle ?? message.toolName);
  const showTitleDetail = Boolean(
    titleDetail &&
    ((!messaging && titleDetail !== toolHeadingName(registryTool)) ||
      (revealOpen && (revealField === "title" || revealField === "tool_name")))
  );
  const readOnlyPath =
    registryTool === "Read" &&
    status !== "running" &&
    status !== "pending" &&
    !hasOutput &&
    !failed &&
    !hasExtraReadInput(args) &&
    message.toolResult?.rawOutput == null;
  const showExpandedBody =
    showTitleDetail ||
    showArtifactResult ||
    failed ||
    message.toolResult?.rawOutput != null ||
    hasOutput ||
    matchedField !== null ||
    (!readOnlyPath && ((isSpecialized && Boolean(message.toolTarget)) || hasToolInput(args)));

  return {
    display,
    messaging,
    bodyVariant,
    preview,
    previewTitle,
    previewVariant,
    // Built on demand: a closed row must not serialize its complete input and output.
    readPayload: () => formatToolPayload(message),
    status,
    errorMessage,
    stateWord,
    diffStat,
    matchedField,
    showArtifactResult,
    browserStep,
    // The title says which page. The host says where it is.
    previewPage: page !== null,
    previewDetail: page && browserStep?.title ? browserStepHost(browserStep) : null,
    showExpandedBody: message.details
      ? message.details.expandable || showTitleDetail || matchedField !== null || failed
      : showExpandedBody,
    showTitleDetail,
    titleDetail,
  };
}
