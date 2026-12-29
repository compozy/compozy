import * as sideMessages from "@compozy/i18n/messages/composer_states";
import * as m from "@compozy/i18n/messages/session_side";
import { useLocale } from "@compozy/i18n/react";
import {
  AssistantRuntimeProvider,
  type ThreadMessage,
  useAui,
  useExternalStoreRuntime,
} from "@assistant-ui/react";
import {
  InputGroup,
  InputGroupButton,
  InputGroupTextarea,
  isImeKey,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { ArrowUp, Paperclip } from "@compozy/ui/icons";
import { type ReactNode, useRef } from "react";

import { SessionComposerDropRoot } from "@/components/assistant-ui/session-attachment-drop-overlay";
import { SessionAttachmentTile } from "@/components/assistant-ui/session-attachment-tile";
import type { SessionComposerCommand } from "@/components/assistant-ui/session-command-menu-model";
import { SessionComposerToolbar } from "@/components/assistant-ui/session-composer-toolbar";
import { SessionVoiceButton } from "@/components/assistant-ui/session-voice-button";
import { AgentCommandSelect } from "@/systems/agent";
import { RuntimeSelector } from "@/systems/runtime";

import type { SessionSideDraft } from "../../contexts/session-side-panel-state";
import type { SideDraftComposerModel } from "../../hooks/use-side-draft-composer";
import { useSideDraftTextSync } from "../../hooks/use-side-draft-text-sync";
import { formatAttachmentBytes } from "../../lib/session-attachment-items";
import { readClipboardPaste } from "../../lib/session-attachment-paste";
import { appendToComposerDraft } from "../../lib/session-side";
import type { SessionPayload } from "../../types";
import { SessionComposerMCP } from "../session-composer-mcp";
import { SessionSideComposerShortcuts } from "./session-side-composer-shortcuts";

const NO_MESSAGES: ThreadMessage[] = [];

/**
 * Dictation writes through an assistant-ui composer: this scope gives the draft one of its own,
 * kept in step with the draft text in both directions.
 */
function DraftVoiceScope({ children }: { children: ReactNode }) {
  const runtime = useExternalStoreRuntime({ messages: NO_MESSAGES, onNew: async () => undefined });
  return <AssistantRuntimeProvider runtime={runtime}>{children}</AssistantRuntimeProvider>;
}

/** The draft's staged files; a locked composer (viewer, or a sent question) keeps them. */
function DraftAttachments({
  draft,
  locked,
  onRemove,
}: {
  draft: SessionSideDraft;
  locked: boolean;
  onRemove: (localId: string) => void;
}) {
  const locale = useLocale();

  if (draft.attachments.length === 0) return null;
  return (
    <ul
      aria-label={m.session_side_attachments({}, { locale })}
      className="m-0 flex list-none flex-nowrap items-start gap-2 overflow-x-auto p-0 py-0.5 [scrollbar-width:none]"
      data-testid="side-composer-attachments"
    >
      {draft.attachments.map(item => (
        <SessionAttachmentTile
          key={item.localId}
          model={{
            id: item.localId,
            name: item.name,
            mimeType: item.mimeType,
            bytes: item.bytes,
            sizeLabel:
              item.state === "uploading"
                ? m.session_side_saving({}, { locale })
                : formatAttachmentBytes(item.bytes, locale),
            state: item.state,
            retryable: false,
          }}
          {...(locked ? {} : { onRemove: () => onRemove(item.localId) })}
        />
      ))}
    </ul>
  );
}

function AttachButton({
  disabled,
  onAttach,
}: {
  disabled: boolean;
  onAttach: (files: readonly File[]) => void;
}) {
  const locale = useLocale();

  const input = useRef<HTMLInputElement>(null);
  return (
    <>
      <input
        className="hidden"
        data-testid="side-composer-file-input"
        multiple
        onChange={event => {
          onAttach(Array.from(event.target.files ?? []));
          event.target.value = "";
        }}
        ref={input}
        type="file"
      />
      <Tooltip>
        <TooltipTrigger
          render={
            <InputGroupButton
              aria-label={sideMessages.composer_states_side_attach({}, { locale })}
              data-testid="side-composer-attach-button"
              disabled={disabled}
              onClick={() => input.current?.click()}
              size="tool-icon"
              type="button"
            />
          }
        >
          <Paperclip aria-hidden="true" className="size-4" />
        </TooltipTrigger>
        <TooltipContent>{sideMessages.composer_states_side_attach({}, { locale })}</TooltipContent>
      </Tooltip>
    </>
  );
}

function DraftSelectors({ model, disabled }: { model: SideDraftComposerModel; disabled: boolean }) {
  const { runtimeOptions } = model;
  return (
    <>
      <AgentCommandSelect
        agents={model.agents}
        disabled={disabled}
        error={model.agentsError}
        loading={model.agentsLoading}
        onChange={next => {
          if (next) model.onAgentChange(next);
        }}
        triggerTestId="side-composer-agent-select"
        value={model.agentName || null}
        variant="composer"
      />
      <RuntimeSelector
        disabled={disabled || runtimeOptions.providers.length === 0}
        loading={runtimeOptions.loading}
        models={runtimeOptions.models}
        onChange={model.onRuntimeChange}
        onRefreshCatalog={runtimeOptions.refresh}
        onSpeedChange={model.onSpeedChange}
        providers={runtimeOptions.providers}
        refreshing={runtimeOptions.refreshing}
        retainUnavailableOptions
        speed={model.runtimeSpeed}
        triggerTestId="side-composer-runtime-select"
        value={model.runtimeValue}
        variant="composer"
      />
    </>
  );
}

export interface SessionSideDraftComposerProps {
  draft: SessionSideDraft;
  model: SideDraftComposerModel;
  /** The source session: files stage under it and its MCP servers carry over. */
  parent: SessionPayload;
  workspaceId: string;
  commands: readonly SessionComposerCommand[];
  disabled: boolean;
}

function DraftComposerSurface({
  draft,
  model,
  parent,
  workspaceId,
  commands,
  disabled,
}: SessionSideDraftComposerProps) {
  const locale = useLocale();

  const aui = useAui();
  const setText = useSideDraftTextSync(draft.text, model.onTextChange);
  const locked = disabled || model.sent;
  const questionRef = useRef<HTMLTextAreaElement>(null);
  return (
    // The session composer marker: dictation owns Enter here (to stop recording), not Send. The
    // insets are those of `SessionComposer`, so the composer stays in place when the side chat opens.
    <div
      className="flex min-w-0 shrink-0 flex-col gap-2 bg-canvas px-4 pt-2 pb-5"
      data-composer-mode="draft"
      data-slot="session-composer"
      data-testid="side-chat-new-panel"
    >
      {model.runtimeError ? (
        <p className="px-1 text-form-hint text-destructive" role="alert">
          {model.runtimeError}
        </p>
      ) : null}
      <SessionComposerDropRoot
        disabled={locked}
        fileReferences={
          locked
            ? undefined
            : {
                sessionId: parent.id,
                workspaceId,
                // The mention resolves later than the drop: join it to the text of that moment.
                onText: text => {
                  setText(appendToComposerDraft(aui.composer.getState().text, text));
                  questionRef.current?.focus();
                },
              }
        }
        onFiles={model.onAttach}
      >
        <InputGroup variant="composer">
          <div className="flex min-w-0 flex-col gap-2">
            <DraftAttachments draft={draft} locked={locked} onRemove={model.onRemoveAttachment} />
            <InputGroupTextarea
              aria-label={sideMessages.composer_states_side_question_label({}, { locale })}
              autoFocus
              className="max-h-40 min-h-10 text-body leading-relaxed text-fg"
              data-testid="side-chat-question-input"
              disabled={disabled}
              onChange={event => setText(event.target.value)}
              onPaste={event => {
                // Pasted files stage like picked ones; pasted text stays a normal paste.
                if (locked) return;
                const { files, keepsText } = readClipboardPaste(event.clipboardData);
                if (files.length > 0) model.onAttach(files);
                if (!keepsText) event.preventDefault();
              }}
              ref={questionRef}
              onKeyDown={event => {
                if (event.key !== "Enter" || event.shiftKey || isImeKey(event)) return;
                event.preventDefault();
                model.send();
              }}
              placeholder={sideMessages.composer_states_side_question_placeholder({}, { locale })}
              rows={2}
              value={draft.text}
            />
            <SessionComposerToolbar
              action={
                <InputGroupButton
                  aria-label={sideMessages.composer_states_side_ask_in_side_chat({}, { locale })}
                  className="shrink-0"
                  data-testid="side-chat-question-send"
                  disabled={disabled || !model.canSend}
                  onClick={() => {
                    model.send();
                    // The button disables with the send: typing goes on in the question.
                    questionRef.current?.focus();
                  }}
                  size="send"
                  type="button"
                >
                  <ArrowUp aria-hidden="true" strokeWidth={2} />
                </InputGroupButton>
              }
              selectors={<DraftSelectors disabled={locked} model={model} />}
              testId="side-composer-action-row"
            >
              <AttachButton disabled={locked} onAttach={model.onAttach} />
              {/* The side chat replaces this composer, and a dictation can't move with it. */}
              <SessionVoiceButton disabled={locked} />
              <SessionComposerMCP session={parent} />
              <SessionSideComposerShortcuts
                commands={commands}
                disabled={disabled}
                onInsert={token =>
                  setText(draft.text.trim() ? `${draft.text.trimEnd()} ${token} ` : `${token} `)
                }
                sessionId={parent.id}
                workspaceId={workspaceId}
              />
            </SessionComposerToolbar>
          </div>
        </InputGroup>
      </SessionComposerDropRoot>
    </div>
  );
}

/**
 * The "New side chat" composer (`_uiux.md` S2, approved proto): question, agent, runtime, staged
 * files, dictation, the source session's MCP servers, and `/` and `@` tools on the shared
 * `@container` toolbar. Never a worktree control or a context meter: a side chat has neither.
 */
export function SessionSideDraftComposer(props: SessionSideDraftComposerProps) {
  return (
    <DraftVoiceScope key={props.draft.id}>
      <DraftComposerSurface {...props} />
    </DraftVoiceScope>
  );
}
