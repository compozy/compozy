/**
 * Composer presentations for `session-checkpoint-rewind-01-thread`:
 * 1. The `/rewind` slash command popover rendered directly above the composer
 *    (`_uiux.md` S4), matching `SessionComposerCommandMenu` classes and tokens.
 * 2. The inline Edit message mode bar (`_uiux.md` US-007) when the operator
 *    clicks **Edit message** on a user turn.
 */
import {
  ArrowUp,
  Eraser,
  GitFork,
  MessageSquare,
  Paperclip,
  RotateCcw,
  type LucideIcon,
} from "@compozy/ui/icons";
import { useState } from "react";

import { Button, cn, InputGroup, InputGroupButton } from "@compozy/ui";

import {
  TRIGGER_MENU_ITEMS_CLASS,
  TRIGGER_MENU_POPOVER_CLASS,
  TRIGGER_MENU_ROW_GEOMETRY,
  TRIGGER_MENU_ROW_ICON_WELL,
  TRIGGER_MENU_ROW_LABEL,
} from "@/components/assistant-ui/session-composer-trigger-menu-classes";
import { ThreadContentRail } from "@/components/assistant-ui/session-thread-content-rail";
import {
  RuntimeSelector,
  type RuntimeModelOption,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
} from "@/systems/runtime/components/runtime-selector";

import { RUNTIME_MODELS, RUNTIME_PROVIDERS } from "../always-on-agents-shared/sessions-fixtures";
import { RewindDefaultComposer } from "./rewind-window";

interface SlashCommandRow {
  token: string;
  label: string;
  description: string;
  icon: LucideIcon;
  highlighted?: boolean;
}

const SESSION_SLASH_COMMANDS: readonly SlashCommandRow[] = [
  {
    token: "/rewind",
    label: "Rewind",
    description: "Rewind conversation and files to an earlier checkpoint",
    icon: RotateCcw,
    highlighted: true,
  },
  {
    token: "/side",
    label: "Side chat",
    description: "Ask a side question while this session keeps working",
    icon: MessageSquare,
  },
  {
    token: "/fork",
    label: "Fork",
    description: "Start a second session from this conversation",
    icon: GitFork,
  },
  {
    token: "/clear",
    label: "Clear",
    description: "Start a fresh conversation in this session",
    icon: Eraser,
  },
];

/**
 * Renders the composer with `/rewind` typed and the real slash command popover
 * open directly above it, alongside `/side`, `/fork`, and `/clear`.
 */
export function RewindSlashComposer({
  onSelectRewind,
  onDismiss,
}: {
  onSelectRewind: () => void;
  onDismiss: () => void;
}) {
  const [runtime, setRuntime] = useState<RuntimeSelectorValue>({
    provider: "claude",
    model: "claude-opus-5-5",
    reasoning_effort: "",
  });

  return (
    <div className="bg-canvas" data-testid="composer-shell">
      <ThreadContentRail className="mx-auto w-full max-w-3xl pt-2 pb-5" inset="px-4">
        <div className="group/composer relative flex min-w-0 flex-col gap-2 px-2">
          <div
            aria-label="Session commands"
            className={TRIGGER_MENU_POPOVER_CLASS}
            data-testid="composer-command-menu"
          >
            <div className={TRIGGER_MENU_ITEMS_CLASS}>
              <div
                className="eyebrow px-2 pt-2 pb-1 text-muted-foreground"
                data-testid="composer-command-section"
              >
                Session
              </div>
              {SESSION_SLASH_COMMANDS.map(command => {
                const Icon = command.icon;
                return (
                  <button
                    className={cn(
                      TRIGGER_MENU_ROW_GEOMETRY,
                      "group/trigger-row cursor-pointer text-left text-fg outline-none select-none transition-colors duration-fast ease-out hover:bg-surface-2",
                      command.highlighted && "bg-surface-2"
                    )}
                    data-command-token={command.token}
                    data-highlighted={command.highlighted ? "" : undefined}
                    data-testid="composer-command-item"
                    key={command.token}
                    onClick={() => {
                      if (command.token === "/rewind") {
                        onSelectRewind();
                      } else {
                        onDismiss();
                      }
                    }}
                    type="button"
                  >
                    <span
                      className={cn(
                        TRIGGER_MENU_ROW_ICON_WELL,
                        command.highlighted ? "text-fg" : "text-muted-foreground"
                      )}
                    >
                      <Icon aria-hidden="true" className="size-3.5" />
                    </span>
                    <span className={TRIGGER_MENU_ROW_LABEL}>
                      <span className="shrink-0 font-medium">{command.label}</span>
                      <span className="truncate text-transcript-caption text-subtle">
                        {command.description}
                      </span>
                    </span>
                    <span className="ms-auto shrink-0 font-mono text-badge tracking-mono text-faint">
                      {command.token}
                    </span>
                  </button>
                );
              })}
            </div>
          </div>

          <InputGroup variant="composer">
            <div className="flex min-w-0 flex-col gap-transcript-inline-gap">
              <div className="flex min-h-6 items-center text-body leading-relaxed text-fg">
                <span className="font-mono text-fg">/rewind</span>
                <span aria-hidden="true" className="ms-0.5 inline-block h-4 w-0.5 bg-fg/80" />
              </div>
              <div className="flex min-h-(--size-button-icon-default) min-w-0 items-end justify-end gap-2">
                <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                  <RuntimeSelector
                    models={RUNTIME_MODELS as unknown as RuntimeModelOption[]}
                    onChange={setRuntime}
                    providers={RUNTIME_PROVIDERS as RuntimeProviderOption[]}
                    value={runtime}
                    variant="composer"
                  />
                  <InputGroupButton
                    aria-label="Attach files"
                    size="tool-icon"
                    type="button"
                    variant="quiet"
                  >
                    <Paperclip aria-hidden="true" className="size-3.5" />
                  </InputGroupButton>
                </div>
                <InputGroupButton
                  aria-label="Run /rewind"
                  onClick={onSelectRewind}
                  size="send"
                  type="button"
                  variant="default"
                >
                  <ArrowUp aria-hidden="true" className="size-3.5" />
                </InputGroupButton>
              </div>
            </div>
          </InputGroup>
        </div>
      </ThreadContentRail>
    </div>
  );
}

/**
 * Interactive composer with the inline Edit message banner shown when the
 * operator clicks **Edit message** in `populated-idle` (proving US-007 coexistence).
 */
export function RewindEditModeComposer({
  editingText,
  onCancelEdit,
  onSubmitEdit,
}: {
  editingText: string;
  onCancelEdit: () => void;
  onSubmitEdit: () => void;
}) {
  return (
    <RewindDefaultComposer
      above={
        <div
          className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 rounded-lg bg-sunken px-3.5 py-2 text-form-hint leading-snug text-muted-foreground"
          data-testid="composer-edit-banner"
          role="status"
        >
          <span className="min-w-0 flex-1 wrap-anywhere">
            <span className="font-medium text-fg">Editing message</span> · Sending replaces this
            message and later replies. Files and tool effects stay.
          </span>
          <Button onClick={onCancelEdit} size="xs" type="button" variant="quiet">
            Cancel edit
          </Button>
        </div>
      }
      draftText={editingText}
      onSubmit={onSubmitEdit}
      placeholder="Edit your message…"
    />
  );
}
