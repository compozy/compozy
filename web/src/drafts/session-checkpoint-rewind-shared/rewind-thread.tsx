/**
 * Realistic session transcript for `session-checkpoint-rewind-01-thread`.
 * Reuses production `@compozy/ui` primitives (`Button`, `CopyIconButton`, `Empty`,
 * `ToolCallRow`, `TranscriptDisclosure`) plus `SessionAttachmentFileCard` and
 * `SessionChangedFilesRowView` to match the real CompozyOS thread surface.
 */
import {
  FileCode,
  GitFork,
  MessageSquare,
  Pencil,
  RotateCcw,
  SquareTerminal,
  X,
} from "@compozy/ui/icons";
import { useLayoutEffect, useRef, useState } from "react";

import {
  Button,
  cn,
  CopyIconButton,
  Empty,
  Markdown,
  StateGlyph,
  ToolCallRow,
  TranscriptDisclosure,
  TypingDots,
} from "@compozy/ui";

import { SessionChangedFilesRowView } from "@/components/assistant-ui/session-changed-files-row";
import { SessionAttachmentFileCard } from "@/systems/session/components/session-attachment-file-card";

import type { RewindThreadTurn, RewindToolItem } from "./rewind-fixtures";

function AgentTurn({ children }: { children: string }) {
  return (
    <Markdown className="text-transcript-message text-fg" compact="relaxed">
      {children}
    </Markdown>
  );
}

function WorkingLine({ who }: { who: string }) {
  return (
    <p className="flex items-center gap-2 text-small-body text-muted-foreground" role="status">
      <StateGlyph size="sm" state="running" />
      {who} is working
      <TypingDots />
    </p>
  );
}

const TOOL_ICON = {
  read: FileCode,
  run: SquareTerminal,
  edit: Pencil,
} as const;

const ACTIONS_ROW_CLASS =
  "flex min-w-0 flex-wrap items-center justify-end gap-1.5 text-transcript-meta text-muted-foreground tabular-nums";

function RewindToolRow({ tool }: { tool: RewindToolItem }) {
  const hasStat = tool.additions !== undefined;
  return (
    <ToolCallRow
      icon={TOOL_ICON[tool.kind]}
      preview={tool.object}
      previewVariant="chip"
      stat={
        hasStat ? (
          <>
            <span className="font-medium text-success">+{tool.additions}</span>
            <span className="font-medium text-destructive">−{tool.deletions}</span>
          </>
        ) : undefined
      }
      statLabel={hasStat ? `${tool.additions} additions, ${tool.deletions} deletions` : undefined}
      status={tool.status}
      toolName={tool.verb}
    />
  );
}

function RewindUserTurnRow({
  turn,
  busyForEdit,
  busyForRewind,
  readOnly,
  onEditMessage,
  onRewindToHere,
}: {
  turn: Extract<RewindThreadTurn, { role: "user" }>;
  busyForEdit: boolean;
  busyForRewind: boolean;
  readOnly: boolean;
  onEditMessage?: (turn: Extract<RewindThreadTurn, { role: "user" }>) => void;
  onRewindToHere?: (turn: Extract<RewindThreadTurn, { role: "user" }>) => void;
}) {
  const hasText = turn.text.trim().length > 0;
  const attachments = turn.attachments ?? [];

  return (
    <div
      className="group/message flex w-full min-w-0 justify-end"
      data-checkpoint-index={turn.checkpointIndex}
      data-testid={`rewind-user-turn-${turn.checkpointIndex}`}
    >
      <div className="flex max-w-[80%] min-w-0 flex-col items-end gap-1.5">
        {attachments.length > 0 ? (
          <div
            className="flex flex-wrap justify-end gap-1.5"
            data-testid={`user-turn-attachments-${turn.checkpointIndex}`}
          >
            {attachments.map(attachment => (
              <SessionAttachmentFileCard
                extension={attachment.extension}
                filename={attachment.filename}
                href="#attachment-preview"
                key={attachment.id}
                onClick={event => event.preventDefault()}
                sizeLabel={attachment.sizeLabel}
              />
            ))}
          </div>
        ) : null}

        {hasText ? (
          <div
            className="w-fit max-w-full min-w-0 rounded-xl bg-chat-fill-user px-3.5 py-2 text-transcript-message leading-relaxed [overflow-wrap:anywhere] text-fg"
            data-testid="user-message-bubble"
          >
            {turn.text}
          </div>
        ) : null}

        <div
          className={ACTIONS_ROW_CLASS}
          data-testid={`user-message-actions-${turn.checkpointIndex}`}
        >
          <span className="text-subtle tabular-nums">{turn.timestampLabel}</span>

          {hasText ? (
            <CopyIconButton
              copiedLabel="Copied"
              copiedToastLabel="Message copied"
              copyFailedToastLabel="Couldn't copy message"
              copyLabel="Copy message"
              value={turn.text}
              variant="quiet"
            />
          ) : null}

          {readOnly ? null : (
            <>
              <Button
                aria-label="Fork from here"
                data-testid={`user-message-fork-${turn.checkpointIndex}`}
                disabled={busyForEdit}
                onClick={() => undefined}
                size="xs"
                type="button"
                variant="quiet"
              >
                <GitFork aria-hidden="true" />
                Fork from here
              </Button>

              {hasText ? (
                <Button
                  aria-label="Edit message"
                  data-testid={`user-message-edit-${turn.checkpointIndex}`}
                  disabled={busyForEdit}
                  onClick={() => onEditMessage?.(turn)}
                  size="xs"
                  type="button"
                  variant="quiet"
                >
                  <Pencil aria-hidden="true" />
                  Edit message
                </Button>
              ) : null}

              <Button
                aria-label="Rewind to here"
                data-testid={`user-message-rewind-to-here-${turn.checkpointIndex}`}
                disabled={busyForRewind}
                onClick={() => onRewindToHere?.(turn)}
                size="xs"
                type="button"
                variant="quiet"
              >
                <RotateCcw aria-hidden="true" />
                Rewind to here
              </Button>
            </>
          )}
        </div>
      </div>
    </div>
  );
}

function RewindAgentTurnRow({ turn }: { turn: Extract<RewindThreadTurn, { role: "agent" }> }) {
  const [toolsOpen, setToolsOpen] = useState(false);
  const [filesExpanded, setFilesExpanded] = useState(turn.changedFiles?.defaultExpanded === true);
  const tools = turn.tools ?? [];

  return (
    <div className="flex flex-col gap-2.5" data-testid={`rewind-agent-turn-${turn.id}`}>
      {turn.worked && tools.length > 0 ? (
        <div className="flex flex-col gap-1.5">
          <TranscriptDisclosure
            expanded={toolsOpen}
            icon={null}
            label={turn.worked}
            onToggle={() => setToolsOpen(value => !value)}
            variant="turn"
          />
          {toolsOpen ? (
            <div className="flex flex-col gap-0.5">
              {tools.map(tool => (
                <RewindToolRow key={tool.id} tool={tool} />
              ))}
            </div>
          ) : null}
        </div>
      ) : tools.length > 0 ? (
        <div className="flex flex-col gap-0.5">
          {tools.map(tool => (
            <RewindToolRow key={tool.id} tool={tool} />
          ))}
        </div>
      ) : null}

      <AgentTurn>{turn.text}</AgentTurn>

      {turn.changedFiles ? (
        <SessionChangedFilesRowView
          onToggle={() => setFilesExpanded(value => !value)}
          row={{
            id: `${turn.id}-files`,
            kind: "changed_files",
            files: [...turn.changedFiles.files],
            additions: turn.changedFiles.additions,
            deletions: turn.changedFiles.deletions,
            expanded: filesExpanded,
          }}
        />
      ) : null}
    </div>
  );
}

export interface RewindThreadProps {
  turns: readonly RewindThreadTurn[];
  busyForEdit?: boolean;
  busyForRewind?: boolean;
  readOnly?: boolean;
  workingLabel?: string | null;
  pinToBottom?: boolean;
  onEditMessage?: (turn: Extract<RewindThreadTurn, { role: "user" }>) => void;
  onRewindToHere?: (turn: Extract<RewindThreadTurn, { role: "user" }>) => void;
}

export function RewindThread({
  turns,
  busyForEdit = false,
  busyForRewind = false,
  readOnly = false,
  workingLabel = null,
  pinToBottom = true,
  onEditMessage,
  onRewindToHere,
}: RewindThreadProps) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const scroller = scrollRef.current;
    if (!scroller) return;
    if (!pinToBottom) {
      scroller.scrollTop = 0;
      return;
    }
    const snap = () => {
      scroller.scrollTop = scroller.scrollHeight;
    };
    snap();
    const raf = window.requestAnimationFrame(snap);
    return () => window.cancelAnimationFrame(raf);
  }, [pinToBottom, turns, workingLabel]);

  if (turns.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center p-6">
        <Empty
          description="Send a message to start this session. CompozyOS saves a checkpoint before every turn."
          fill={false}
          icon={MessageSquare}
          size="compact"
          title="No messages yet"
        />
      </div>
    );
  }

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-y-auto"
      data-slot="rewind-transcript"
      ref={scrollRef}
    >
      <div
        className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-4 py-5 sm:px-6 sm:py-6"
        ref={contentRef}
      >
        {turns.map(turn =>
          turn.role === "user" ? (
            <RewindUserTurnRow
              busyForEdit={busyForEdit}
              busyForRewind={busyForRewind}
              key={turn.id}
              onEditMessage={onEditMessage}
              onRewindToHere={onRewindToHere}
              readOnly={readOnly}
              turn={turn}
            />
          ) : (
            <RewindAgentTurnRow key={turn.id} turn={turn} />
          )
        )}
        {workingLabel ? <WorkingLine who={workingLabel} /> : null}
      </div>
    </div>
  );
}

/** Pure queue strip matching `SessionQueueStrip`'s sunken inset above the composer. */
export function RewindQueuePreviewStrip({
  items,
  onClearAll,
}: {
  items: ReadonlyArray<{ id: string; position: number; text: string }>;
  onClearAll?: () => void;
}) {
  return (
    <div
      className="flex flex-col overflow-hidden rounded-lg bg-sunken pb-1"
      data-testid="composer-queued-prompts"
    >
      <div className="flex h-8 items-center gap-2 pr-1.5 pl-3.5 text-eyebrow text-subtle">
        <span className="min-w-0 truncate">
          <span className="font-mono text-muted-foreground tabular-nums">{items.length}</span>{" "}
          queued
        </span>
        <span className="flex-1" />
        <Button
          className="text-muted-foreground hover:text-fg"
          onClick={onClearAll}
          size="xs"
          type="button"
          variant="ghost"
        >
          Clear all
        </Button>
      </div>
      <div className="flex flex-col">
        {items.map(item => (
          <div
            className="flex min-h-8 items-center gap-2.5 px-3.5 py-1 text-small-body text-fg-2"
            key={item.id}
          >
            <span className="font-mono text-eyebrow text-faint tabular-nums">#{item.position}</span>
            <span className="min-w-0 flex-1 truncate">{item.text}</span>
            <Button
              aria-label={`Remove queued message ${item.position}`}
              className={cn("text-subtle hover:text-fg")}
              onClick={onClearAll}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <X aria-hidden="true" />
            </Button>
          </div>
        ))}
      </div>
    </div>
  );
}
