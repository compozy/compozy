import {
  ArrowUp,
  Gauge,
  GitBranch,
  MessageSquare,
  MessagesSquare,
  Paperclip,
} from "@compozy/ui/icons";
import { useEffect, useState, type ReactNode } from "react";

import {
  Button,
  InputGroup,
  InputGroupButton,
  InputGroupTextarea,
  Markdown,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  TypingDots,
  type TopbarSlotValue,
} from "@compozy/ui";

import { SessionAttachmentTile } from "@/components/assistant-ui/session-attachment-tile";
import { DraftShell } from "@/drafts/always-on-agents-shared/draft-shell";
import { RuntimeSelector } from "@/systems/runtime/components/runtime-selector";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import {
  DEFAULT_MAIN_RUNTIME,
  MAIN_PROJECT_NAME,
  MAIN_SESSION_TITLE,
  MAIN_TRANSCRIPT_TURNS,
  MAIN_WORKTREE_NAME,
  SAMPLE_ATTACHMENTS,
  SIDE_RUNTIME_MODELS,
  SIDE_RUNTIME_PROVIDERS,
} from "./fixtures";
import { SessionActionsMenuDraft, summarizeSideChats } from "./session-actions-menu-draft";
import { SideChatDrawer } from "./side-chat-drawer";
import type { SideChatWorkspace } from "./use-side-chat-workspace";

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export interface SideChatSessionWindowProps {
  workspace: SideChatWorkspace;
  viewer?: boolean;
  /** Pin the floating "Ask in side chat" selection toolbar open over the main transcript excerpt. */
  showSelectionToolbar?: boolean;
  /** Highlight main composer with `/btw` command hint chip. */
  showBtwCommandHint?: boolean;
  extraOverlay?: ReactNode;
}

/**
 * Full CompozyOS session window chrome hosting the main session transcript + composer
 * alongside the resizable Side Chat v2 drawer.
 */
export function SideChatSessionWindow({
  workspace,
  viewer = false,
  showSelectionToolbar = false,
  showBtwCommandHint = false,
  extraOverlay,
}: SideChatSessionWindowProps) {
  const [drawerWidth, setDrawerWidth] = useState(460);
  const [selectedMainText, setSelectedMainText] = useState<string | null>(null);
  const [mainRuntime, setMainRuntime] = useState(DEFAULT_MAIN_RUNTIME);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.altKey && event.key.toLowerCase() === "s") {
        event.preventDefault();
        workspace.setPanelOpen(prev => !prev);
        return;
      }
      if (event.key !== "Escape") return;
      if (
        workspace.deleteDialogSideId ||
        workspace.closeConfirmSideId ||
        workspace.closedPopoverOpen ||
        workspace.moreActionsOpen
      ) {
        return;
      }
      if (workspace.renamingSideId) {
        workspace.setRenamingSideId(null);
      } else if (workspace.subagentDrillIn) {
        workspace.setSubagentDrillIn(null);
      } else if (workspace.panelOpen) {
        workspace.setPanelOpen(false);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [workspace]);

  const handleMainTranscriptMouseUp = () => {
    if (workspace.mainReadOnly || viewer) return;
    const text = window.getSelection()?.toString().trim() ?? "";
    setSelectedMainText(text.length > 0 ? text : null);
  };

  const stats = summarizeSideChats(workspace);
  const topbar: TopbarSlotValue = {
    actions: <SessionActionsMenuDraft viewer={viewer} workspace={workspace} />,
  };

  const mainWorking = workspace.mainStatusKind === "working";
  const activeSelectionExcerpt =
    selectedMainText ??
    (showSelectionToolbar ? (MAIN_TRANSCRIPT_TURNS[1]?.selectableExcerpt ?? null) : null);

  return (
    <div className="h-dvh w-full overflow-hidden">
      <DraftShell
        activeTabId="active-session"
        app="sessions"
        className="h-full"
        glyph={<MessageSquare />}
        leading={
          <WorkspaceBadge
            identity={{ kind: "project", name: MAIN_PROJECT_NAME }}
            variant="chrome"
          />
        }
        notifications={stats.attention ? 1 : 0}
        overlay={extraOverlay}
        scope={MAIN_PROJECT_NAME}
        sessionBadge={stats.attention ? 1 : 0}
        tabs={[
          {
            id: "active-session",
            title: MAIN_SESSION_TITLE,
            glyph: <StateGlyph size="sm" state={mainWorking ? "running" : "done"} />,
          },
          { id: "sibling-tab", title: "Review OpenAPI DTOs" },
        ]}
        title={MAIN_SESSION_TITLE}
        topbar={topbar}
      >
        <div className="relative flex min-h-0 min-w-0 flex-1 overflow-hidden bg-canvas">
          <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
            <div
              className="relative flex min-h-0 flex-1 flex-col overflow-y-auto"
              data-testid="main-session-transcript"
              onMouseUp={handleMainTranscriptMouseUp}
            >
              <div className="mx-auto flex w-full max-w-2xl flex-col gap-5 px-6 py-6">
                {MAIN_TRANSCRIPT_TURNS.map(turn =>
                  turn.role === "user" ? (
                    <div className="flex w-full justify-end" key={turn.id}>
                      <div className="max-w-[85%] rounded-lg bg-surface-2 px-4 py-3 text-body leading-relaxed text-fg">
                        {turn.text}
                      </div>
                    </div>
                  ) : (
                    <div className="relative flex flex-col gap-2" key={turn.id}>
                      {turn.selectableExcerpt && showSelectionToolbar ? (
                        <div className="flex flex-col gap-2">
                          <p className="text-transcript-message text-fg">
                            I&apos;ve staged the Goose migration and updated the repository layer.
                            Before flipping the dual-read flag, note two subtle invariants:
                          </p>
                          <div className="relative">
                            {activeSelectionExcerpt ? (
                              <div
                                className="mb-2 inline-flex items-center gap-1 rounded-md border border-line bg-popover px-1.5 py-1 shadow-pop"
                                data-testid="main-selection-ask-toolbar"
                                role="toolbar"
                              >
                                <Button
                                  data-testid="ask-in-side-chat-button"
                                  onClick={() => {
                                    workspace.askExcerptInSideChat(activeSelectionExcerpt);
                                    setSelectedMainText(null);
                                  }}
                                  size="xs"
                                  type="button"
                                  variant="quiet"
                                >
                                  <MessagesSquare aria-hidden="true" data-icon="inline-start" />
                                  Ask in side chat
                                </Button>
                              </div>
                            ) : null}
                            <p className="rounded-xs bg-accent/18 px-1.5 py-1 text-transcript-message text-fg">
                              1. {turn.selectableExcerpt}
                            </p>
                          </div>
                          <p className="text-transcript-message text-fg">
                            2. Adding{" "}
                            <code className="font-mono text-small-body">
                              (invoice_id, created_at DESC)
                            </code>{" "}
                            avoids the temp B-tree sort during backfill, keeping p99 reads under 4
                            ms while WAL checkpoints run concurrently.
                          </p>
                        </div>
                      ) : (
                        <Markdown className="text-transcript-message text-fg" compact="relaxed">
                          {turn.text}
                        </Markdown>
                      )}
                    </div>
                  )
                )}

                {selectedMainText && !showSelectionToolbar ? (
                  <div
                    className="sticky bottom-3 self-start rounded-md border border-line bg-popover px-1.5 py-1 shadow-pop"
                    data-testid="main-selection-ask-toolbar"
                    role="toolbar"
                  >
                    <Button
                      data-testid="ask-in-side-chat-button"
                      onClick={() => {
                        workspace.askExcerptInSideChat(selectedMainText);
                        setSelectedMainText(null);
                      }}
                      size="xs"
                      type="button"
                      variant="quiet"
                    >
                      <MessagesSquare aria-hidden="true" data-icon="inline-start" />
                      Ask in side chat
                    </Button>
                  </div>
                ) : null}

                {mainWorking ? (
                  <p
                    className="flex items-center gap-2 text-small-body text-muted-foreground"
                    role="status"
                  >
                    <StateGlyph size="sm" state="running" />
                    General is working
                    <TypingDots />
                  </p>
                ) : null}
              </div>
            </div>

            <div className="shrink-0 border-t border-line-soft bg-canvas px-4 pt-2.5 pb-4">
              <div className="mx-auto flex w-full max-w-2xl flex-col gap-2">
                {showBtwCommandHint ? (
                  <div
                    className="flex items-center justify-between gap-2 rounded-md border border-line-soft bg-canvas-soft px-3 py-1.5 text-small-body"
                    data-testid="main-btw-command-hint"
                  >
                    <span className="flex items-center gap-2 text-fg-2">
                      <code className="rounded-xs bg-surface-2 px-1.5 py-0.5 font-mono text-micro text-fg-strong">
                        /btw
                      </code>
                      <span>
                        Alias for <code className="font-mono text-micro">/side</code> · forwards
                        staged attachments to a new side chat without touching this turn
                      </span>
                    </span>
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
                              sizeLabel: formatBytes(att.bytes),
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
                      disabled={viewer || workspace.mainReadOnly}
                      onChange={event => workspace.setMainComposerDraft(event.target.value)}
                      onKeyDown={event => {
                        if (
                          event.key !== "Enter" ||
                          event.shiftKey ||
                          event.nativeEvent.isComposing
                        )
                          return;
                        event.preventDefault();
                        workspace.submitMainComposer();
                      }}
                      placeholder="Reply to main session, or type /side or /btw…"
                      ref={workspace.mainComposerRef}
                      rows={2}
                      value={workspace.mainComposerDraft}
                    />

                    <div className="flex min-h-(--size-button-icon-default) items-center justify-between gap-2">
                      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                        <RuntimeSelector
                          disabled={viewer || workspace.mainReadOnly}
                          models={SIDE_RUNTIME_MODELS}
                          onChange={setMainRuntime}
                          providers={SIDE_RUNTIME_PROVIDERS}
                          value={mainRuntime}
                          variant="composer"
                        />
                        <span
                          className="inline-flex h-7 items-center gap-1.5 rounded-pill px-2 text-micro text-fg-2"
                          data-testid="main-composer-worktree-chip"
                        >
                          <GitBranch aria-hidden="true" className="size-3.5 text-subtle" />
                          <span className="max-w-36 truncate font-mono">{MAIN_WORKTREE_NAME}</span>
                        </span>
                        <span
                          className="inline-flex h-7 items-center gap-1 rounded-pill px-2 font-mono text-micro text-subtle tabular-nums"
                          data-testid="main-composer-context-chip"
                        >
                          <Gauge aria-hidden="true" className="size-3.5" />
                          42%
                        </span>
                        <Tooltip>
                          <TooltipTrigger
                            render={
                              <InputGroupButton
                                aria-label="Attach files to main composer"
                                disabled={viewer || workspace.mainReadOnly}
                                onClick={() => {
                                  const next =
                                    SAMPLE_ATTACHMENTS[
                                      workspace.mainComposerAttachments.length %
                                        SAMPLE_ATTACHMENTS.length
                                    ]!;
                                  workspace.setMainComposerAttachments(prev =>
                                    prev.some(item => item.localId === next.localId)
                                      ? prev
                                      : [...prev, next]
                                  );
                                }}
                                size="tool-icon"
                                type="button"
                              />
                            }
                          >
                            <Paperclip aria-hidden="true" className="size-4" />
                          </TooltipTrigger>
                          <TooltipContent>Attach files</TooltipContent>
                        </Tooltip>
                      </div>

                      <InputGroupButton
                        aria-label="Send to main session"
                        data-testid="main-composer-send"
                        disabled={
                          viewer ||
                          workspace.mainReadOnly ||
                          (workspace.mainComposerDraft.trim() === "" &&
                            workspace.mainComposerAttachments.length === 0)
                        }
                        onClick={workspace.submitMainComposer}
                        size="send"
                        type="button"
                      >
                        <ArrowUp aria-hidden="true" strokeWidth={2} />
                      </InputGroupButton>
                    </div>
                  </div>
                </InputGroup>
              </div>
            </div>
          </div>

          {workspace.panelOpen ? (
            <div className="relative flex h-full shrink-0">
              <div
                aria-label="Resize side chat panel"
                className="w-1 cursor-col-resize bg-transparent transition-colors hover:bg-accent/40"
                onMouseDown={downEvent => {
                  downEvent.preventDefault();
                  const startX = downEvent.clientX;
                  const startWidth = drawerWidth;
                  const onMove = (moveEvent: MouseEvent) => {
                    const delta = startX - moveEvent.clientX;
                    setDrawerWidth(Math.min(640, Math.max(360, startWidth + delta)));
                  };
                  const onUp = () => {
                    window.removeEventListener("mousemove", onMove);
                    window.removeEventListener("mouseup", onUp);
                  };
                  window.addEventListener("mousemove", onMove);
                  window.addEventListener("mouseup", onUp);
                }}
                role="separator"
              />
              <SideChatDrawer
                onMainStatusActivate={() => workspace.mainComposerRef.current?.focus()}
                viewer={viewer}
                widthPx={drawerWidth}
                workspace={workspace}
              />
            </div>
          ) : null}
        </div>
      </DraftShell>
    </div>
  );
}
