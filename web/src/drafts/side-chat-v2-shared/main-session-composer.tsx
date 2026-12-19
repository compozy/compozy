import { ArrowUp, Gauge, GitBranch, Paperclip } from "@compozy/ui/icons";
import { useState } from "react";

import {
  InputGroup,
  InputGroupButton,
  InputGroupTextarea,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { SessionComposerToolbar } from "@/components/assistant-ui/session-composer-toolbar";
import { SessionAttachmentTile } from "@/components/assistant-ui/session-attachment-tile";
import { RuntimeSelector } from "@/systems/runtime/components/runtime-selector";

import {
  DEFAULT_MAIN_RUNTIME,
  MAIN_WORKTREE_NAME,
  SAMPLE_ATTACHMENTS,
  SIDE_RUNTIME_MODELS,
  SIDE_RUNTIME_PROVIDERS,
} from "./fixtures";
import { HelpHint } from "./help-hint";
import type { SideChatWorkspace } from "./hooks/use-side-chat-workspace";
import { formatAttachmentBytes } from "./workspace-helpers";

/**
 * Main session composer — deliberately carries Worktree and Context usage controls
 * so the hard exclusion of both from Side Chat v2 composers is visually unmistakable.
 */
export function MainSessionComposer({
  workspace,
  viewer,
  showBtwCommandHint,
}: {
  workspace: SideChatWorkspace;
  viewer: boolean;
  showBtwCommandHint: boolean;
}) {
  const [mainRuntime, setMainRuntime] = useState(() => DEFAULT_MAIN_RUNTIME);
  const disabled = viewer || workspace.mainReadOnly;
  const canSend =
    !disabled &&
    (workspace.mainComposerDraft.trim().length > 0 || workspace.mainComposerAttachments.length > 0);

  const addSampleMainAttachment = () => {
    const next =
      SAMPLE_ATTACHMENTS[workspace.mainComposerAttachments.length % SAMPLE_ATTACHMENTS.length]!;
    workspace.setMainComposerAttachments(prev =>
      prev.some(item => item.localId === next.localId) ? prev : [...prev, next]
    );
  };

  return (
    <div className="shrink-0 border-t border-line-soft bg-canvas px-4 pt-2.5 pb-4">
      <div className="mx-auto flex w-full max-w-2xl flex-col gap-2">
        {showBtwCommandHint ? (
          <div
            className="flex items-center gap-2 px-1 text-small-body text-fg-2"
            data-testid="main-btw-command-hint"
          >
            <code className="font-mono text-fg">/btw</code>
            Send this message and its files to a new side chat
            <HelpHint content="Use /btw or /side to ask a question while the main session keeps working." />
          </div>
        ) : null}

        <InputGroup variant="composer">
          <div className="flex min-w-0 flex-col gap-2">
            {workspace.mainComposerAttachments.length > 0 ? (
              <ul
                aria-label="Main composer attachments"
                className="m-0 flex list-none flex-nowrap items-start gap-2 overflow-x-auto p-0 py-0.5"
                data-testid="main-composer-attachments"
              >
                {workspace.mainComposerAttachments.map(att => (
                  <SessionAttachmentTile
                    key={att.localId}
                    model={{
                      id: att.localId,
                      name: att.name,
                      mimeType: att.mimeType,
                      sizeLabel: formatAttachmentBytes(att.bytes),
                      state: att.state,
                      retryable: false,
                    }}
                    onRemove={() =>
                      workspace.setMainComposerAttachments(prev =>
                        prev.filter(item => item.localId !== att.localId)
                      )
                    }
                  />
                ))}
              </ul>
            ) : null}

            <InputGroupTextarea
              aria-label="Main session prompt"
              className="max-h-36 min-h-8 text-body leading-relaxed text-fg"
              data-testid="main-composer-input"
              disabled={disabled}
              onChange={event => workspace.setMainComposerDraft(event.target.value)}
              onKeyDown={event => {
                if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing)
                  return;
                event.preventDefault();
                if (canSend) workspace.submitMainComposer();
              }}
              placeholder="Reply to main session, or type /side or /btw…"
              ref={workspace.mainComposerRef}
              rows={2}
              value={workspace.mainComposerDraft}
            />

            <SessionComposerToolbar
              selectors={
                <RuntimeSelector
                  disabled={disabled}
                  models={SIDE_RUNTIME_MODELS}
                  onChange={setMainRuntime}
                  providers={SIDE_RUNTIME_PROVIDERS}
                  value={mainRuntime}
                  variant="composer"
                />
              }
              action={
                <InputGroupButton
                  aria-label="Send to main session"
                  data-testid="main-composer-send"
                  disabled={!canSend}
                  onClick={workspace.submitMainComposer}
                  size="send"
                  type="button"
                >
                  <ArrowUp aria-hidden="true" strokeWidth={2} />
                </InputGroupButton>
              }
            >
              <span
                className="inline-flex h-7 items-center gap-1.5 rounded-pill px-2 text-micro text-fg-2"
                title={MAIN_WORKTREE_NAME}
                data-testid="main-composer-worktree-chip"
              >
                <GitBranch aria-hidden="true" className="size-3.5 text-subtle" />
                <span className="max-w-36 truncate font-mono @max-[540px]/composer:sr-only">
                  {MAIN_WORKTREE_NAME}
                </span>
              </span>
              <span
                className="inline-flex h-7 items-center gap-1 rounded-pill px-2 font-mono text-micro text-subtle tabular-nums"
                title="42% of context used"
                data-testid="main-composer-context-chip"
              >
                <Gauge aria-hidden="true" className="size-3.5" />
                <span className="@max-[400px]/composer:sr-only">42%</span>
              </span>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <InputGroupButton
                      aria-label="Attach files to main composer"
                      disabled={disabled}
                      onClick={addSampleMainAttachment}
                      size="tool-icon"
                      type="button"
                    />
                  }
                >
                  <Paperclip aria-hidden="true" className="size-4" />
                </TooltipTrigger>
                <TooltipContent>Attach files</TooltipContent>
              </Tooltip>
            </SessionComposerToolbar>
          </div>
        </InputGroup>
      </div>
    </div>
  );
}
