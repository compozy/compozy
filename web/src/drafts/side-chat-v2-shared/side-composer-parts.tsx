import { ArrowUp, AtSign, Ellipsis, Square, SquareSlash, X } from "@compozy/ui/icons";

import { useRef } from "react";
import {
  Button,
  InputGroupButton,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import { SessionAttachmentTile } from "@/components/assistant-ui/session-attachment-tile";

import type { SideChatQueuedPrompt, SideChatStagedAttachment } from "./types";
import { formatAttachmentBytes } from "./workspace-helpers";

const SIDE_COMMAND_CATALOG = [
  {
    cmd: "/compact",
    label: "Compact context",
    available: true,
    note: "Ask the agent to compact its context window.",
  },
  {
    cmd: "/side",
    label: "Open side chat",
    available: false,
    note: "Side chats can't open side chats.",
  },
  {
    cmd: "/btw",
    label: "Side chat alias",
    available: false,
    note: "Side chats can't open side chats.",
  },
  {
    cmd: "/goal",
    label: "Set Goal",
    available: false,
    note: "Set Goals in the main session.",
  },
  {
    cmd: "/worktree",
    label: "Change worktree",
    available: false,
    note: "Change worktrees in the main session.",
  },
] as const;

const SAMPLE_MENTIONS = [
  "@internal/session/side.go",
  "@internal/store/globaldb/global_db_session_side.go",
  "@internal/session/derive_replace.go",
] as const;

export function SideComposerQueueStrip({
  prompts,
  onRemove,
}: {
  prompts: readonly SideChatQueuedPrompt[];
  onRemove?: (id: string) => void;
}) {
  if (prompts.length === 0) return null;
  return (
    <div
      className="flex max-h-32 flex-col gap-1 overflow-y-auto px-2 py-1"
      data-testid="side-composer-queue-strip"
    >
      <span className="text-micro font-medium text-subtle">Queued ({prompts.length})</span>
      {prompts.map(item => (
        <div className="flex items-center gap-2 text-small-body text-fg" key={item.id}>
          <span className="min-w-0 flex-1 truncate">{item.text}</span>
          {onRemove ? (
            <Button
              aria-label="Remove queued message"
              onClick={() => onRemove(item.id)}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <X aria-hidden="true" className="size-3" />
            </Button>
          ) : null}
        </div>
      ))}
    </div>
  );
}

export function SideComposerAttachmentsRail({
  attachments,
  onRemove,
}: {
  attachments: readonly SideChatStagedAttachment[];
  /** Absent while the composer is read-only: the files stay staged. */
  onRemove?: (localId: string) => void;
}) {
  if (attachments.length === 0) return null;
  return (
    <ul
      aria-label="Attachments"
      className="m-0 flex list-none flex-nowrap items-start gap-2 overflow-x-auto p-0 py-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      data-testid="side-composer-attachments"
    >
      {attachments.map(att => (
        <SessionAttachmentTile
          key={att.localId}
          model={{
            id: att.localId,
            name: att.name,
            mimeType: att.mimeType,
            sizeLabel: formatAttachmentBytes(att.bytes),
            state: att.state,
            retryable: att.state === "error",
          }}
          {...(onRemove ? { onRemove: () => onRemove(att.localId) } : {})}
        />
      ))}
    </ul>
  );
}

export type SideShortcutPanel = "tools" | "commands" | "mentions" | null;

function SideComposerCommandList({ onPick }: { onPick: (command: string) => void }) {
  return (
    <>
      <p className="px-2 py-1.5 text-small-body font-medium text-fg">Side chat commands</p>
      {SIDE_COMMAND_CATALOG.map(item => (
        <button
          className={cn(
            "flex min-h-10 w-full items-center gap-3 rounded-md px-2.5 py-2 text-left text-small-body transition-colors",
            item.available
              ? "text-fg hover:bg-surface-2"
              : "cursor-not-allowed text-muted-foreground"
          )}
          disabled={!item.available}
          key={item.cmd}
          onClick={() => onPick(`${item.cmd} `)}
          title={item.note}
          type="button"
        >
          <code className="min-w-20 font-mono">{item.cmd}</code>
          {item.label}
        </button>
      ))}
    </>
  );
}

export function SideComposerShortcuts({
  disabled,
  panel,
  onChange,
  onCommand,
  onMention,
}: {
  disabled: boolean;
  panel: SideShortcutPanel;
  onChange: (panel: SideShortcutPanel) => void;
  onCommand: (command: string) => void;
  onMention: (mention: string) => void;
}) {
  const anchor = useRef<HTMLDivElement>(null);
  const showTools = panel === "tools";
  const buttonSize = showTools ? "tool" : "tool-icon";
  const buttonClass = showTools ? "w-full justify-start" : undefined;
  const shortcutButtons = (
    <>
      <InputGroupButton
        aria-label="Slash commands"
        className={buttonClass}
        data-testid="side-composer-commands-button"
        disabled={disabled}
        onClick={() => onChange("commands")}
        size={buttonSize}
        title="Slash commands"
        type="button"
      >
        <SquareSlash aria-hidden="true" className="size-4" />
        {showTools ? "Slash commands" : null}
      </InputGroupButton>
      <InputGroupButton
        aria-label="Mention file"
        className={buttonClass}
        data-testid="side-composer-mentions-button"
        disabled={disabled}
        onClick={() => onChange("mentions")}
        size={buttonSize}
        title="Mention file"
        type="button"
      >
        <AtSign aria-hidden="true" className="size-4" />
        {showTools ? "Mention file" : null}
      </InputGroupButton>
    </>
  );
  return (
    <Popover open={panel !== null} onOpenChange={open => onChange(open ? "tools" : null)}>
      <div ref={anchor} className="flex items-center">
        <PopoverTrigger
          render={
            <InputGroupButton
              aria-label="More tools"
              className="data-[popup-open]:bg-selected @[540px]/composer:hidden"
              disabled={disabled}
              size="tool-icon"
              title="More tools"
              type="button"
            />
          }
        >
          <Ellipsis aria-hidden="true" className="size-4" />
        </PopoverTrigger>
        {!showTools ? (
          <div className="hidden items-center gap-1 @[540px]/composer:inline-flex">
            {shortcutButtons}
          </div>
        ) : null}
      </div>
      <PopoverContent
        align="end"
        anchor={anchor}
        aria-label={
          showTools ? "More tools" : panel === "commands" ? "Slash commands" : "Mention file"
        }
        className={cn(
          "max-h-(--available-height) gap-0.5 overflow-y-auto p-1.5",
          showTools ? "w-48" : "w-80"
        )}
        side="top"
      >
        {showTools ? shortcutButtons : null}
        {panel === "commands" ? (
          <SideComposerCommandList
            onPick={cmd => {
              onCommand(cmd);
              onChange(null);
            }}
          />
        ) : null}
        {panel === "mentions" ? (
          <>
            <p className="px-2 py-1.5 text-small-body font-medium text-fg">Mention a file</p>
            {SAMPLE_MENTIONS.map(mention => (
              <Button
                className="h-auto min-h-10 w-full justify-start rounded-md px-2.5 text-left font-mono text-mono-id whitespace-normal wrap-anywhere"
                key={mention}
                onClick={() => {
                  onMention(mention);
                  onChange(null);
                }}
                type="button"
                variant="ghost"
              >
                {mention}
              </Button>
            ))}
          </>
        ) : null}
      </PopoverContent>
    </Popover>
  );
}

export function SideComposerTrailingAction({
  mode,
  prompting,
  canSend,
  disabled = false,
  onSend,
  onStop,
}: {
  mode: "draft" | "active";
  prompting: boolean;
  canSend: boolean;
  /** A read-only composer still shows Stop for a running side chat, but disabled. */
  disabled?: boolean;
  onSend: () => void;
  onStop?: () => void;
}) {
  if (prompting && !canSend) {
    return (
      <Tooltip>
        <TooltipTrigger
          render={
            <InputGroupButton
              aria-label="Stop side chat"
              className="shrink-0 text-muted-foreground hover:bg-destructive-tint hover:text-destructive"
              data-testid="side-composer-stop-button"
              disabled={disabled}
              onClick={onStop}
              size="send"
              type="button"
              variant="secondary"
            />
          }
        >
          <Square aria-hidden="true" className="size-3 fill-current" />
        </TooltipTrigger>
        <TooltipContent>Stop side chat</TooltipContent>
      </Tooltip>
    );
  }
  const label = mode === "draft" ? "Ask in side chat" : prompting ? "Queue reply" : "Send";
  return (
    <InputGroupButton
      aria-label={label}
      className="shrink-0"
      data-testid="side-composer-send-button"
      disabled={!canSend}
      onClick={onSend}
      size="send"
      type="button"
    >
      <ArrowUp aria-hidden="true" strokeWidth={2} />
    </InputGroupButton>
  );
}
