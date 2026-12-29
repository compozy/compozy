import type { ToolEntryRevision, ToolFileDiffStat } from "@compozy/client-core";
import { useCallback, useState, type ReactNode } from "react";
import { useToolCallDetails } from "../hooks/use-tool-call-details";
import {
  diffStatLabel,
  formatToolPayload,
  toolCallPresentation,
} from "../lib/tool-call-presentation";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { SessionToolCallFrame } from "./session-browser-tool-step";
import { SessionToolCallPreview } from "./session-tool-call-preview";
import { SessionToolImages } from "./session-tool-images";
import { Button, CopyIconButton, Spinner, ToolCallRow } from "@compozy/ui";

import { deferComponent } from "@/lib/defer-component";

import { useDisclosureChoice } from "../hooks/use-disclosure-choice";
import { isDeliberateTerminalTool, readSupervisedTerminalId } from "../lib/session-terminal-tools";
import { ToolCallInspector, type InspectorPermissions } from "./tool-call-inspector";
import { TranscriptToolIcon } from "./tool-renderers/tool-icon";
import { toolIdentity, mcpServerName } from "../lib/tool-identity";
import { toolExitCode } from "../lib/tool-exit-code";
import * as tools from "@compozy/i18n/messages/transcript_tools";
import type { UIMessage } from "../types";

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
export function SessionToolCallRow(props: SessionToolCallRowProps) {
  const [choice, setOwnExpanded] = useDisclosureChoice("row");
  const expanded = Boolean(props.revealOpen || (choice ?? props.defaultExpanded));
  const onExpandedChange = (next: boolean) => {
    if (!next && props.revealOpen) props.onRevealRelease?.();
    setOwnExpanded(next);
  };
  const view = { ...props, expanded, onExpandedChange };
  const revision = props.message.toolRevision;
  if (props.message.details && revision) {
    return (
      <ReferencedToolCallRow
        {...view}
        revision={revision}
        waitForView={choice === null && !props.revealOpen && Boolean(props.defaultExpanded)}
      />
    );
  }
  return <ToolCallView {...view} />;
}

type ToolCallViewProps = SessionToolCallRowProps & {
  expanded: boolean;
  onExpandedChange: (next: boolean) => void;
  pendingBody?: ReactNode;
  readDetails?: () => Promise<UIMessage>;
};

function ReferencedToolCallRow({
  revision,
  waitForView,
  ...props
}: ToolCallViewProps & {
  revision: ToolEntryRevision;
  waitForView: boolean;
}) {
  const locale = useLocale();
  const [visible, setVisible] = useState(false);
  const observe = waitForView && !visible && typeof IntersectionObserver !== "undefined";
  // Observe the actual body mount. A terminal row may render after its lazy import completes.
  const observeBody = useCallback(
    (node: HTMLDivElement | null) => {
      if (!node || !observe) return;
      const observer = new IntersectionObserver(entries => {
        if (entries.some(entry => entry.isIntersecting)) setVisible(true);
      });
      observer.observe(node);
      return () => observer.disconnect();
    },
    [observe]
  );
  const details = useToolCallDetails(props.message, revision, props.expanded && !observe);
  const pendingBody = details.message ? undefined : (
    <div
      ref={observeBody}
      className="flex min-h-[2lh] items-center gap-2 text-small-body text-muted-foreground"
    >
      {details.failed ? (
        <>
          <span role="alert" className="text-destructive">
            {m.transcript_cards_couldnt_load_tool_details({}, { locale })}
          </span>
          <Button type="button" size="xs" variant="quiet" onClick={details.retry}>
            {m.transcript_cards_retry({}, { locale })}
          </Button>
        </>
      ) : details.loading ? (
        <Spinner aria-label={m.transcript_cards_loading_tool_details({}, { locale })} />
      ) : null}
    </div>
  );
  return (
    <ToolCallView
      {...props}
      message={details.message ?? props.message}
      pendingBody={pendingBody}
      readDetails={details.message ? undefined : details.read}
    />
  );
}

function ToolCallView(props: ToolCallViewProps) {
  const { message } = props;
  if (
    isDeliberateTerminalTool(toolIdentity(message)) &&
    (message.details?.terminal_id ?? readSupervisedTerminalId(message.toolResult?.rawOutput))
  ) {
    return (
      <DeferredSessionTerminalToolRow
        message={message}
        permissions={props.permissions}
        controlledExpanded={props.expanded}
        onExpandedChange={props.onExpandedChange}
        pendingBody={props.pendingBody}
        revealField={props.revealField}
        partIndex={props.partIndex}
        revealOpen={props.revealOpen}
        onRail={props.onRail}
      />
    );
  }
  return <ToolCallInspectorRow {...props} />;
}

function ToolCallInspectorRow({
  message,
  permissions,
  expanded,
  onExpandedChange,
  pendingBody,
  readDetails,
  partIndex,
  revealOpen = false,
  revealField,
  turnSettled = false,
  interrupted = false,
  turnFailed = false,
}: ToolCallViewProps) {
  const locale = useLocale();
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
      errorMessage={pendingBody ? undefined : presentation.errorMessage}
      actions={
        <CopyIconButton
          value={
            readDetails ? () => readDetails().then(formatToolPayload) : presentation.readPayload
          }
          copyLabel={m.transcript_cards_copy_tool_details({}, { locale })}
          copiedLabel={m.transcript_cards_tool_details_copied({}, { locale })}
          copyFailedLabel={m.transcript_cards_couldnt_copy_tool_details({}, { locale })}
          copyFailedToastLabel={m.transcript_cards_couldnt_copy_tool_details({}, { locale })}
          className="text-subtle hover:text-fg"
        />
      }
      expanded={expanded}
      onExpandedChange={onExpandedChange}
      statLabel={statLabel}
      stat={
        statLabel ? (
          <ToolCallStat stateWord={presentation.stateWord} diffStat={presentation.diffStat} />
        ) : undefined
      }
    >
      {hasInspector
        ? (pendingBody ?? (
            <ToolCallInspector
              permissions={permissions}
              message={message}
              messaging={presentation.messaging}
              readPayload={presentation.readPayload}
              titleDetail={presentation.showTitleDetail ? presentation.titleDetail : undefined}
              matchedField={presentation.matchedField}
              showArtifactResult={presentation.showArtifactResult}
            />
          ))
        : null}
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
