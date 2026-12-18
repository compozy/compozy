import { ArrowUp, AtSign, Square, SquareSlash, X } from "@compozy/ui/icons";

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
      className="flex flex-col gap-1 rounded-md border border-line-soft bg-canvas-soft px-2.5 py-2"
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
  onRemove: (localId: string) => void;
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
          onRemove={() => onRemove(att.localId)}
        />
      ))}
    </ul>
  );
}

export function SideComposerCommandMenu({
  open,
  disabled,
  onOpenChange,
  onPick,
}: {
  open: boolean;
  disabled: boolean;
  onOpenChange: (next: boolean) => void;
  onPick: (cmd: string) => void;
}) {
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger
        render={
          <InputGroupButton
            aria-label="Slash commands"
            data-testid="side-composer-commands-button"
            disabled={disabled}
            size="tool-icon"
            type="button"
          />
        }
      >
        <SquareSlash aria-hidden="true" className="size-3.5" />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-76 p-1.5" side="top">
        <p className="px-2 py-1 text-micro font-medium text-subtle">Side chat commands</p>
        {SIDE_COMMAND_CATALOG.map(item => (
          <button
            className={cn(
              "flex w-full flex-col gap-0.5 rounded-md px-2 py-1.5 text-left transition-colors",
              item.available ? "text-fg hover:bg-surface-2" : "cursor-not-allowed opacity-55"
            )}
            disabled={!item.available}
            key={item.cmd}
            onClick={() => {
              onPick(`${item.cmd} `);
              onOpenChange(false);
            }}
            type="button"
          >
            <span className="flex items-center gap-2 text-small-body">
              <code className="font-mono font-medium">{item.cmd}</code>
              <span className="text-muted-foreground">{item.label}</span>
            </span>
            <span className="text-micro text-subtle">{item.note}</span>
          </button>
        ))}
      </PopoverContent>
    </Popover>
  );
}

export function SideComposerMentionMenu({
  open,
  disabled,
  onOpenChange,
  onPick,
}: {
  open: boolean;
  disabled: boolean;
  onOpenChange: (next: boolean) => void;
  onPick: (mention: string) => void;
}) {
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger
        render={
          <InputGroupButton
            aria-label="Mention file"
            data-testid="side-composer-mentions-button"
            disabled={disabled}
            size="tool-icon"
            type="button"
          />
        }
      >
        <AtSign aria-hidden="true" className="size-3.5" />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-1.5" side="top">
        <p className="px-2 py-1 text-micro font-medium text-subtle">Mention workspace file</p>
        {SAMPLE_MENTIONS.map(mention => (
          <button
            className="flex w-full items-center rounded-md px-2 py-1.5 text-left font-mono text-mono-id text-fg hover:bg-surface-2"
            key={mention}
            onClick={() => {
              onPick(mention);
              onOpenChange(false);
            }}
            type="button"
          >
            {mention}
          </button>
        ))}
      </PopoverContent>
    </Popover>
  );
}

export function SideComposerTrailingAction({
  mode,
  prompting,
  canSend,
  onSend,
  onStop,
}: {
  mode: "draft" | "active";
  prompting: boolean;
  canSend: boolean;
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
