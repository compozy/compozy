import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { ComposerPrimitive } from "@assistant-ui/react";
import { LexicalComposerInput } from "@assistant-ui/react-lexical";
import { SessionComposerLinkPlugin } from "./session-composer-link-plugin";
import { use, type ReactNode } from "react";
import { SessionMessageEditContext } from "./session-message-edit-context";

import { Button, InputGroup } from "@compozy/ui";

import { notifyUser } from "@/lib/user-feedback";
import { cn } from "@/lib/utils";
import {
  SessionQueueStrip,
  useSessionPromptRefusal,
  type QueuedPrompt,
  type SessionBusyInputMode,
  type SessionSendOutcome,
  type UnconfirmedSend,
} from "@/systems/session";
import { SESSION_FOCUS_TARGET } from "@/systems/session/lib/session-focus-target";
import type { SessionPromptCapability } from "@/systems/session/lib/session-prompt-capability";
import { commandItemPresentation } from "./session-command-menu-model";
import { SessionComposerDirectiveChip } from "./session-composer-chip";
import { SessionComposerMentionMenu } from "./session-composer-mention-menu";
import { MENTION_DIRECTIVE_TYPE } from "./session-mention-model";
import {
  SessionComposerCommandMenu,
  type SessionComposerCommandCatalog,
} from "./session-composer-command-menu";
import {
  SessionBusyEnterPlugin,
  SessionCommandScopePlugin,
  SessionComposerFocusClaimPlugin,
  SessionComposerHandleBridge,
  SessionComposerPastePlugin,
  SessionDirectiveBoundaryPlugin,
  SessionMentionTriggerPlugin,
} from "./session-composer-lexical-plugins";
import { SessionAttachmentStrip } from "./session-attachment-strip";
import { SessionComposerDropRoot } from "./session-attachment-drop-overlay";
import { SessionComposerActionRow } from "./session-composer-action-row";
import { SessionComposerFeedbackNote } from "./session-composer-feedback-note";
import {
  useSessionComposerActionsContext,
  useSessionComposerMetaContext,
  useSessionComposerStateContext,
} from "./hooks/use-session-composer-context";
import type { SessionBusyInputHandler } from "./hooks/use-session-busy-input-actions";
import type { SessionComposerState } from "./hooks/use-session-composer-state";
import { useMentionWorkspaceId } from "./hooks/use-mention-workspace-id";
import { useSessionComposerMentions } from "./hooks/use-session-composer-mentions";
import { ThreadContentRail, type SessionThreadContentInset } from "./session-thread-content-rail";
import { SESSION_THREAD_CONTENT_INSET_DEFAULT } from "./session-thread-content-rail-constants";
import { SessionComposerProvider } from "./session-composer-provider";

export type { SessionBusyInputHandler } from "./hooks/use-session-busy-input-actions";

/**
 * Where the composer stands in a stop: `stopping` from the first activation
 * until the daemon confirms the stop landed (US-009.AC-1); `idle` otherwise.
 */
export type SessionComposerStopPhase = "idle" | "stopping";

/**
 * Claims a submission before it reaches this session (`/side <question>`, `_uiux.md` S1): idle
 * Enter, the busy verbs, and the Send control all ask it first, so a claimed text never becomes a
 * message in this session's thread.
 */
/** A file staged in the composer, as a claimed submission sees it. */
export interface SessionComposerSubmittedAttachment {
  /** The composer's own attachment id. */
  localId: string;
  /** The id the daemon gave the saved file. */
  serverId: string;
  name: string;
  mimeType: string;
  bytes: number;
}

/** What a claimed submission carries: the text, and the files staged beside it. */
export interface SessionComposerClaimedSubmission {
  text: string;
  /** Every staged file, saved or not. */
  attachmentCount: number;
  /** The staged files the daemon already saved. */
  attachments: readonly SessionComposerSubmittedAttachment[];
  /** Why the staged files can't be sent yet (a file still saving or refused), else null. */
  attachmentBlocker: string | null;
}

/**
 * How a claimed submission settled: `false` keeps the draft where it was typed, `true` clears the
 * text, and `{ consumeAttachments: true }` clears the text and the files it took with it.
 */
export type SessionComposerSubmitResult = boolean | { consumeAttachments: true };

export interface SessionComposerSubmitInterceptor {
  claims: (text: string) => boolean;
  submit: (
    submission: SessionComposerClaimedSubmission
  ) => SessionComposerSubmitResult | Promise<SessionComposerSubmitResult>;
}

export interface SessionComposerProps {
  commandCatalog?: SessionComposerCommandCatalog;
  commandCatalogStatus?: "loading" | "ready";
  onCommandCatalogOpen?: () => void;
  onCommandAction?: (token: string) => boolean;
  submitInterceptor?: SessionComposerSubmitInterceptor;
  canPrompt: boolean;
  onCancelPrompt: () => void;
  onQueuePrompt?: SessionBusyInputHandler;
  onSteerPrompt?: SessionBusyInputHandler;
  isBusyInputPending?: boolean;
  isSessionRunning?: boolean;
  /**
   * While `stopping`, the primary control reads "Stopping…" and drops a second
   * activation; a steer cannot be honored, a queued follow-up still can.
   */
  stopPhase?: SessionComposerStopPhase;
  allowBusyInput?: boolean;
  /** The daemon-owned follow-up default Enter performs during a turn (ADR-002). */
  busyInputDefaultMode?: SessionBusyInputMode;
  queuedPrompts?: QueuedPrompt[];
  onRemoveQueuedPrompt?: (id: string) => void;
  onReplaceQueuedPrompt?: (prompt: QueuedPrompt, message: string) => Promise<unknown>;
  onSteerQueuedPrompt?: (prompt: QueuedPrompt) => void;
  /** Explicit clear-all (`DELETE …/prompt/queue`); the strip offers it only when present. */
  onClearQueue?: (expectedQueuedIds: string[]) => Promise<unknown>;
  /** The daemon's queue cap once a refusal named it; at cap the queue affordances are absent. */
  queueCap?: number | null;
  /** Client-local sends whose acknowledgment was lost; Retry replays the same identity. */
  unconfirmedSends?: UnconfirmedSend[];
  onRetryUnconfirmedSend?: (id: string) => Promise<SessionSendOutcome | void>;
  onDiscardUnconfirmedSend?: (id: string) => void;
  contentInset?: SessionThreadContentInset;
  inactivePlaceholder?: string;
  decisionDock?: ReactNode;
  /** Docked on the editor's top edge (the subagent waiting banner, S5). */
  editorBanner?: ReactNode;
  runtimeControl?: ReactNode;
  environmentControl?: ReactNode;
  contextControl?: ReactNode;
  /** After the context ring: the MCP servers this session can use. */
  mcpControl?: ReactNode;
  /** After the context ring, before the attach button: this session's subagents. */
  subagentControl?: ReactNode;
  /** Beside the attach button: the monitors still waiting to wake this session. */
  monitorControl?: ReactNode;
  processControl?: ReactNode;
  promptImageCapability?: SessionPromptCapability;
  promptEmbeddedContextCapability?: SessionPromptCapability;
  sessionId: string;
  quoteSlot?: ReactNode;
  /** Replaces the idle placeholder, for hosts without the command catalog. */
  placeholder?: string;
  /** `false` removes every way to attach files (button, drop, paste), for hosts that carry text only. */
  attachments?: boolean;
  /** `false` drops the pane fill around the composer, for hosts that sit on the desk wallpaper. */
  backdrop?: boolean;
  /** Focuses the editor when the composer mounts, for hosts that open onto it (the side chat panel). */
  autoFocus?: boolean;
}

export type { SessionComposerCommandCatalog } from "./session-composer-command-menu";

export function SessionComposer(
  props: SessionComposerProps & { composerState: SessionComposerState }
) {
  const edit = use(SessionMessageEditContext);
  return (
    <SessionComposerProvider
      {...props}
      canPrompt={!edit?.pending && (props.canPrompt || Boolean(edit?.active))}
      isSessionRunning={!edit?.active && props.isSessionRunning}
      stopPhase={edit?.active ? "idle" : props.stopPhase}
      allowBusyInput={!edit?.active && props.allowBusyInput}
    >
      <SessionComposerSurface />
    </SessionComposerProvider>
  );
}

function SessionComposerSurface() {
  const state = useSessionComposerStateContext();
  const meta = useSessionComposerMetaContext();
  return (
    <div className={meta.backdrop ? "bg-canvas" : undefined} data-testid="composer-shell">
      <ThreadContentRail
        inset={meta.contentInset ?? SESSION_THREAD_CONTENT_INSET_DEFAULT}
        className="pt-2 pb-5"
      >
        <div className="group/composer relative flex min-w-0 flex-col gap-2">
          {meta.decisionDock}
          {state.showQueuedStrip ? <SessionComposerQueue key={meta.sessionKey} /> : null}
          <div className="flex min-w-0 flex-col">
            {meta.editorBanner}
            <SessionComposerEditor />
          </div>
        </div>
      </ThreadContentRail>
    </div>
  );
}

function SessionComposerQueue() {
  const actions = useSessionComposerActionsContext();
  const meta = useSessionComposerMetaContext();
  return (
    <SessionQueueStrip
      prompts={meta.queuedPrompts}
      unconfirmedSends={meta.unconfirmedSends}
      queueCap={meta.queueCap}
      onSteer={meta.onSteerQueuedPrompt!}
      onRemove={actions.handleRemoveQueuedPrompt}
      sessionKey={meta.sessionKey}
      onSaveEdit={meta.onReplaceQueuedPrompt ? actions.handleSaveQueuedPromptEdit : undefined}
      onClear={meta.onClearQueue}
      onRetryUnconfirmed={
        meta.onRetryUnconfirmedSend ? actions.handleRetryUnconfirmedSend : undefined
      }
      onDiscardUnconfirmed={meta.onDiscardUnconfirmedSend}
      disabled={meta.isBusyInputPending}
    />
  );
}

function SessionComposerEditor() {
  const locale = useLocale();

  const edit = use(SessionMessageEditContext);
  const state = useSessionComposerStateContext();
  const meta = useSessionComposerMetaContext();
  const mentions = useSessionComposerMentions(meta.sessionId, meta.canPrompt);
  const refusal = useSessionPromptRefusal(meta.sessionId);
  return (
    <ComposerPrimitive.Unstable_TriggerPopoverRoot>
      <SessionComposerCommandMenu
        catalog={meta.commandCatalog}
        scope={state.commandScope}
        isCatalogLoading={meta.commandCatalogStatus === "loading"}
        onOpen={meta.onCommandCatalogOpen}
      />
      {mentions.workspaceId ? (
        <SessionComposerMentionMenu
          workspaceId={mentions.workspaceId}
          sessionId={meta.sessionId}
          trigger={meta.canPrompt ? state.mentionTrigger : null}
          recents={state.mentionRecents}
        />
      ) : null}
      <SessionComposerDropRoot
        disabled={!meta.canPrompt || !meta.attachments}
        fileReferences={mentions.fileReferences}
      >
        <InputGroup variant="composer">
          <ComposerPrimitive.Root
            className="flex min-w-0 flex-col gap-transcript-inline-gap"
            data-slot="session-composer"
            data-testid="session-composer-stack"
            onSubmit={event => {
              if (!edit?.active) return;
              event.preventDefault();
              void edit.submit();
            }}
            onKeyDown={event => {
              if (event.key !== "Escape" || !edit?.active) return;
              // An open menu, an input method, or a popup of the composer took this Escape.
              if (event.defaultPrevented || event.nativeEvent.isComposing) return;
              if (!(event.target instanceof Node && event.currentTarget.contains(event.target)))
                return;
              event.preventDefault();
              event.stopPropagation();
              edit.cancel();
            }}
          >
            {edit?.active ? (
              <div
                className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-form-hint leading-snug text-muted-foreground"
                role="status"
              >
                <span className="min-w-0 flex-1 wrap-anywhere">
                  <span className="font-medium text-fg">
                    {m.web_chat_editing_message({}, { locale })}
                  </span>
                  {m.web_chat_sending_replaces_this_message_and_later_replies_files({}, { locale })}
                </span>
                <Button
                  variant="quiet"
                  size="xs"
                  disabled={edit.pending}
                  onClick={edit.cancel}
                  type="button"
                >
                  {m.web_chat_cancel_edit({}, { locale })}
                </Button>
              </div>
            ) : null}
            {meta.quoteSlot}
            <SessionAttachmentStrip
              promptEmbeddedContextCapability={meta.promptEmbeddedContextCapability}
              promptImageCapability={meta.promptImageCapability}
            />
            <SessionComposerInput />
            {refusal ? (
              <SessionComposerFeedbackNote
                feedback={{ kind: "prompt-refusal", message: refusal }}
              />
            ) : state.feedback ? (
              <SessionComposerFeedbackNote feedback={state.feedback} />
            ) : null}
            <SessionComposerControls />
          </ComposerPrimitive.Root>
        </InputGroup>
      </SessionComposerDropRoot>
    </ComposerPrimitive.Unstable_TriggerPopoverRoot>
  );
}

function SessionComposerInput() {
  const locale = useLocale();

  const edit = use(SessionMessageEditContext);
  const state = useSessionComposerStateContext();
  const actions = useSessionComposerActionsContext();
  const meta = useSessionComposerMetaContext();
  const mentionsAvailable = useMentionWorkspaceId() !== "";
  return (
    <LexicalComposerInput
      autoFocus={meta.autoFocus}
      aria-label={m.web_chat_session_prompt({}, { locale })}
      data-testid="composer-input"
      data-focus-target={SESSION_FOCUS_TARGET.composer}
      inert={!meta.canPrompt}
      placeholder={
        meta.canPrompt
          ? (meta.placeholder ??
            m.web_chat_send_a_message_type_for_commands_to_mention({}, { locale }))
          : meta.inactivePlaceholder
      }
      submitMode="enter"
      // Escape cancels the edit first; it never stops a turn from under an open edit.
      cancelOnEscape={!edit?.active}
      formatter={state.commandFormatter}
      directiveChip={SessionComposerDirectiveChip}
      directivePluginProps={{
        onDirectiveSelect: item => {
          if (item.type === MENTION_DIRECTIVE_TYPE) {
            actions.recordMentionPick(item);
            return;
          }
          const token = commandItemPresentation(item).token;
          if (!meta.onCommandAction?.(token)) return;
          actions.recordPendingCommandAction(token, state.composerText);
        },
      }}
      className={cn(
        // Lexical renders the placeholder in an aria-hidden sibling of the editor.
        // Let wrapped hints size the same cell, keeping the caret and toolbar clear.
        "grid max-h-72 min-h-6 w-full min-w-0 grid-cols-1 text-body leading-relaxed wrap-anywhere text-fg",
        "[&>.aui-lexical-input]:col-start-1 [&>.aui-lexical-input]:row-start-1",
        "[&>div:has(>.aui-lexical-placeholder)]:pointer-events-none [&>div:has(>.aui-lexical-placeholder)]:col-start-1 [&>div:has(>.aui-lexical-placeholder)]:row-start-1 [&_.aui-lexical-placeholder]:static!",
        !meta.canPrompt ? "opacity-60" : null
      )}
    >
      <SessionComposerHandleBridge
        editing={Boolean(edit?.active)}
        onHandle={actions.setComposerInputElement}
      />
      <SessionComposerFocusClaimPlugin
        sessionId={meta.sessionId}
        enabled={meta.canPrompt && !edit?.active}
      />
      <SessionBusyEnterPlugin
        active={Boolean(edit?.active) || state.busyEnterActive || state.intercepting}
        blocker={state.sendBlocker}
        onBlocked={reason => notifyUser({ message: reason, tone: "warning" })}
        onEnter={
          edit?.active
            ? () => {
                void edit.submit();
              }
            : actions.handleEnterAction
        }
      />
      <SessionCommandScopePlugin setScope={actions.setCommandScope} />
      <SessionDirectiveBoundaryPlugin />
      <SessionComposerLinkPlugin />
      <SessionMentionTriggerPlugin
        onTrigger={actions.observeMentionTrigger}
        onEscape={() => mentionsAvailable && actions.dismissMentionTrigger()}
      />
      {meta.attachments ? <SessionComposerPastePlugin /> : null}
    </LexicalComposerInput>
  );
}

function SessionComposerControls() {
  const state = useSessionComposerStateContext();
  const actions = useSessionComposerActionsContext();
  const meta = useSessionComposerMetaContext();
  return (
    <SessionComposerActionRow
      attachments={meta.attachments}
      hasStagedQuote={state.hasStagedQuote}
      sessionId={meta.sessionId}
      actionState={{
        prompt: meta.canPrompt ? "enabled" : "disabled",
        enterHint: state.enterHint,
        controls: state.showBusyControls
          ? {
              kind: "busy",
              stopping: state.stopping,
            }
          : { kind: "send" },
      }}
      environmentControl={meta.environmentControl}
      contextControl={meta.contextControl}
      mcpControl={meta.mcpControl}
      subagentControl={meta.subagentControl}
      monitorControl={meta.monitorControl}
      processControl={meta.processControl}
      handleDisconnectedSend={
        state.transportDisconnected ? actions.handleDisconnectedSend : undefined
      }
      handleInterceptedSend={state.intercepting ? actions.submitIntercepted : undefined}
      onCancelPrompt={meta.onCancelPrompt}
      promptEmbeddedContextCapability={meta.promptEmbeddedContextCapability}
      promptImageCapability={meta.promptImageCapability}
      runtimeControl={meta.runtimeControl}
    />
  );
}
