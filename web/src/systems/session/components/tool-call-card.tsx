import {
  deriveToolRowStatus,
  fileDiffStatForTool,
  hasToolInput,
  toolResultIsEmpty,
  type ToolFileDiffStat,
} from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { browserStepDisplay, browserStepHost, browserToolStep } from "../lib/browser-tool-step";
import { SessionToolCallFrame } from "./session-browser-tool-step";
import { SessionToolCallPreview } from "./session-tool-call-preview";
import { SessionToolImages } from "./session-tool-images";
import { CopyIconButton, ToolCallRow, type ToolCallStatus } from "@compozy/ui";

import { deferComponent } from "@/lib/defer-component";

import { useDisclosureChoice } from "../hooks/use-disclosure-choice";
import { messagingPreview, messagingToolSummary } from "../lib/messaging-tool";
import { isDeliberateTerminalTool, readSupervisedTerminalId } from "../lib/session-terminal-tools";
import { resolveToolDisplay, type ToolDisplay } from "../lib/tool-display";
import { getToolLabel, getToolSettledLabel, toolHeadingName } from "../lib/tool-labels";
import { ToolCallInspector, type InspectorPermissions } from "./tool-call-inspector";
import { TranscriptToolIcon } from "./tool-renderers/tool-icon";
import { toolIdentity, toolArguments, mcpServerName } from "../lib/tool-identity";
import { toolExitCode } from "../lib/tool-exit-code";
import * as tools from "@compozy/i18n/messages/transcript_tools";
import type { UIMessage } from "../types";
import { isToolBodyField } from "../lib/tool-matched-field";

const DeferredSessionTerminalToolRow = deferComponent(() =>
  import("./session-terminal-tool-row").then(module => module.SessionTerminalToolRow)
);

export interface SessionToolCallRowProps {
  message: UIMessage;
  permissions?: InspectorPermissions;
  defaultExpanded?: boolean;
  /** The projected part this row renders (`data-part-index`), so find can land on it. */
  partIndex?: number;
  /** A find jump needs this body open; layered over the reader's own toggle. */
  revealOpen?: boolean;
  /** The field the daemon matched (`input | output | error | …`): its full payload is shown in the body. */
  revealField?: string;
  /** The reader closed a body a jump held open: the hold is theirs to drop. */
  onRevealRelease?: () => void;
  /**
   * True once the owning turn has settled. Neutral (empty-output) tools show
   * `empty` (Minus) while the turn streams and promote to `success` (Check) only
   * after it settles. Defaults to `false` (assume mid-stream unless told).
   */
  turnSettled?: boolean;
  /** The call was still running when the operator stopped the turn: reads "stopped", no glyph. */
  interrupted?: boolean;
  /**
   * The owning turn ended in a turn-level failure. Only then does a failed call
   * earn the danger glyph; otherwise a failure the turn absorbed reads as a
   * subtle × plus the word "failed" (ADR-009).
   */
  turnFailed?: boolean;
  /** Keep the icon aligned with its rail branch. */
  onRail?: boolean;
}

/** These renderers provide their own frame and scrollable output. */
const FRAMED_BODY_TOOLS = new Set(["Edit", "Write", "Bash"]);

/** Tools with specialized expanded renderers own input+output — no card-level JSON. */
const SPECIALIZED_TOOLS = new Set(["Bash", "Read", "Write", "Edit", "Grep", "Glob", "TodoWrite"]);

/** Serializes original tool identity, title, input, and output for detail copying. */
function formatToolPayload(message: UIMessage): string {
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

function diffStatLabel(additions: number, deletions: number, locale: Locale): string {
  return `${additions} ${additions === 1 ? m.transcript_cards_addition({}, { locale }) : m.transcript_cards_additions({}, { locale })}, ${deletions} ${deletions === 1 ? m.transcript_cards_deletion({}, { locale }) : m.transcript_cards_deletions({}, { locale })}`;
}

function resolveRowStatus({
  outcome,
  interrupted,
  turnFailed,
  derivedStatus,
  hasMessagingState,
}: {
  outcome: string | undefined;
  interrupted: boolean;
  turnFailed: boolean;
  derivedStatus: ToolCallStatus;
  hasMessagingState: boolean;
}): ToolCallStatus {
  if (outcome === "declined" || outcome === "timed_out") return outcome;
  if (outcome === "canceled" || interrupted) return "stopped";
  if (outcome === "failed") return turnFailed ? "failed" : "absorbed";
  if (outcome === "completed" || outcome === "success") {
    return derivedStatus === "empty" && !hasMessagingState ? "empty" : "success";
  }
  if (derivedStatus === "failed" && !turnFailed) return "absorbed";
  if (derivedStatus === "empty" && hasMessagingState) return "success";
  return derivedStatus;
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
function toolCallPresentation({
  locale,
  message,
  turnSettled,
  interrupted,
  turnFailed,
  revealOpen,
  revealField,
}: Required<
  Pick<
    SessionToolCallRowProps,
    "message" | "turnSettled" | "interrupted" | "turnFailed" | "revealOpen"
  >
> &
  Pick<SessionToolCallRowProps, "revealField"> & { locale: Locale }) {
  const registryTool = toolIdentity(message);
  const args = toolArguments(message.toolInput);
  const messaging = messagingToolSummary(
    { ...message, toolName: registryTool, toolInput: args },
    locale
  );
  const derived = deriveToolRowStatus({
    toolError: message.toolError || Boolean(messaging?.failure),
    toolResult: message.toolResult,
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
  const hasOutput = !toolResultIsEmpty(message.toolResult);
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
    status === "success" && message.toolInput
      ? fileDiffStatForTool(registryTool, toolArguments(message.toolInput))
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
    showExpandedBody,
    showTitleDetail,
    titleDetail,
  };
}

type ToolCallDiffStat = ToolFileDiffStat | null;

/** Accessible stat text: the state word, else the spelled-out diff stat. */
function toolCallStatLabel(
  stateWord: string | null,
  diffStat: ToolCallDiffStat,
  locale: Locale
): string | undefined {
  if (stateWord) return stateWord;
  return diffStat ? diffStatLabel(diffStat.additions, diffStat.deletions, locale) : undefined;
}

/** The row's trailing stat: a state word the glyph cannot carry, else the `+a −d` diff stat. */
function ToolCallStat({
  stateWord,
  diffStat,
}: {
  stateWord: string | null;
  diffStat: ToolCallDiffStat;
}) {
  if (stateWord) {
    return (
      <span className="text-subtle" data-testid="tool-call-state-word">
        {stateWord}
      </span>
    );
  }
  if (!diffStat) return null;
  return (
    <>
      {/* Per-call stats stay neutral; the sign carries the meaning. The turn's
          changed-files row is the one place additions/deletions take color. */}
      <span className="font-medium text-subtle">+{diffStat.additions}</span>
      <span className="font-medium text-subtle">−{diffStat.deletions}</span>
    </>
  );
}

function ToolCallBadges({
  server,
  code,
  locale,
}: {
  server?: string;
  code?: number;
  locale: Locale;
}) {
  return (
    <>
      {server ? <ToolCallRow.Badge mono>{server}</ToolCallRow.Badge> : null}
      {code !== undefined ? (
        <ToolCallRow.Badge mono tone="destructive">
          {tools.transcript_tools_exit_code({ code }, { locale })}
        </ToolCallRow.Badge>
      ) : null}
    </>
  );
}

/**
 * Chat-thread tool surface composing `<ToolCallRow>` from `@compozy/ui`: one
 * calm 24px line — verb, then its object as a mono chip ("Read
 * `session-thread.tsx`", "Ran `go test ./...`") — whose status lives in the
 * trailing glyph. Failed rows stay collapsed — failure reads from the × glyph
 * and the exit badge;
 * successful Edit/Write rows carry their per-file `+a −d` stat.
 */
export function SessionToolCallRow({
  message,
  permissions,
  defaultExpanded = false,
  partIndex,
  revealOpen = false,
  revealField,
  onRevealRelease,
  turnSettled = false,
  interrupted = false,
  turnFailed = false,
  onRail = false,
}: SessionToolCallRowProps) {
  const locale = useLocale();
  const [choice, setOwnExpanded] = useDisclosureChoice("row");
  const ownExpanded = choice ?? defaultExpanded;

  if (
    isDeliberateTerminalTool(toolIdentity(message)) &&
    readSupervisedTerminalId(message.toolResult?.rawOutput)
  ) {
    return (
      <DeferredSessionTerminalToolRow
        message={message}
        permissions={permissions}
        defaultExpanded={defaultExpanded}
        partIndex={partIndex}
        revealOpen={revealOpen}
        onRevealRelease={onRevealRelease}
        onRail={onRail}
      />
    );
  }

  const presentation = toolCallPresentation({
    locale,
    message,
    turnSettled,
    interrupted,
    turnFailed,
    revealOpen,
    revealField,
  });
  const server = mcpServerName(message);
  const code =
    presentation.status === "failed" || presentation.status === "absorbed"
      ? toolExitCode(message)
      : undefined;
  const statLabel = toolCallStatLabel(presentation.stateWord, presentation.diffStat, locale);
  const hasInspector = presentation.showExpandedBody || Boolean(permissions?.length);
  const hasBadges = Boolean(server) || code !== undefined;

  const row = (
    <ToolCallRow
      toolName={presentation.display.verb}
      icon={
        <TranscriptToolIcon
          tool={message}
          kind={presentation.display.kind}
          listing={presentation.display.listing}
        />
      }
      badges={
        hasBadges ? <ToolCallBadges server={server} code={code} locale={locale} /> : undefined
      }
      preview={
        presentation.preview ? (
          <SessionToolCallPreview
            title={presentation.previewTitle}
            detail={presentation.previewDetail}
            page={presentation.previewPage}
          >
            {presentation.preview}
          </SessionToolCallPreview>
        ) : undefined
      }
      bodyVariant={presentation.bodyVariant}
      previewVariant={presentation.previewVariant}
      status={presentation.status}
      errorMessage={presentation.errorMessage}
      actions={
        <CopyIconButton
          value={presentation.readPayload}
          copyLabel={m.transcript_cards_copy_tool_details({}, { locale })}
          copiedLabel={m.transcript_cards_tool_details_copied({}, { locale })}
          copyFailedLabel={m.transcript_cards_couldnt_copy_tool_details({}, { locale })}
          className="text-subtle hover:text-fg"
        />
      }
      expanded={ownExpanded || revealOpen}
      onExpandedChange={next => {
        if (!next && revealOpen) onRevealRelease?.();
        setOwnExpanded(next);
      }}
      statLabel={statLabel}
      stat={
        statLabel ? (
          <ToolCallStat stateWord={presentation.stateWord} diffStat={presentation.diffStat} />
        ) : undefined
      }
    >
      {hasInspector ? (
        <ToolCallInspector
          permissions={permissions}
          message={message}
          messaging={presentation.messaging}
          readPayload={presentation.readPayload}
          titleDetail={presentation.showTitleDetail ? presentation.titleDetail : undefined}
          matchedField={presentation.matchedField}
          showArtifactResult={presentation.showArtifactResult}
        />
      ) : null}
    </ToolCallRow>
  );
  return (
    <div data-testid="tool-call-row" data-part-index={partIndex}>
      <SessionToolCallFrame
        browserStep={presentation.browserStep}
        images={<SessionToolImages message={message} />}
      >
        {row}
      </SessionToolCallFrame>
    </div>
  );
}
