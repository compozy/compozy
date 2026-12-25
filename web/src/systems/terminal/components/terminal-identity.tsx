import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Pill,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Bell, Copy, Folder, FolderOpen } from "@compozy/ui/icons";

import type { TerminalIndicator } from "../lib/terminal-badge";
import type { TerminalDirectoryActions } from "../lib/terminal-window-actions";

/** The tab gets the same label through the window's slot, including in a split. */
export function TerminalActivityStatus({
  indicator,
  named = false,
  onFocusRequest,
}: {
  indicator: TerminalIndicator;
  /** The head already names the program, so the mark alone says that it runs. */
  named?: boolean;
  onFocusRequest?: () => void;
}) {
  const locale = useLocale();
  if (indicator.kind === "input" && onFocusRequest) {
    return (
      <Button
        aria-label={m.terminal_focus_request({}, { locale })}
        data-testid="terminal-activity"
        onClick={onFocusRequest}
        size="sm"
        type="button"
        variant="quiet"
      >
        <StateGlyph size="sm" state={indicator.state} />
        {indicator.label}
      </Button>
    );
  }
  if (indicator.kind === "exit") return null;
  const running = indicator.kind === "running";
  return (
    <Pill
      data-testid="terminal-activity"
      form={indicator.kind === "input" ? "tint" : "plain"}
      size="sm"
      tone={running ? "neutral" : "attn"}
    >
      {indicator.kind === "bell" ? (
        <Bell aria-hidden="true" className="size-3" />
      ) : (
        // The mark says "Running vitest", so the program beside it is not read again.
        <StateGlyph
          label={running ? indicator.label : undefined}
          size="sm"
          state={indicator.state}
        />
      )}
      {named && running ? null : (
        <span aria-hidden={running || undefined} className="max-w-32 truncate">
          {indicator.command ?? indicator.label}
        </span>
      )}
    </Pill>
  );
}

/** Only the menu's visible label is shortened. Copy always uses the original path. */
export function TerminalDirectoryMenu({ directory }: { directory: TerminalDirectoryActions }) {
  const locale = useLocale();
  const { cwd, label, onOpen, onCopy } = directory;
  if (!cwd) return null;
  return (
    <DropdownMenu>
      <Tooltip>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              render={
                <Button
                  aria-label={m.terminal_current_directory({ path: cwd }, { locale })}
                  // A narrow head has no room for a readable path: the icon opens the menu.
                  className="min-w-0 max-w-48 shrink font-mono text-eyebrow text-subtle @max-md/topbar:size-button-icon-sm @max-md/topbar:shrink-0 @max-md/topbar:px-0"
                  data-testid="terminal-directory"
                  size="sm"
                  type="button"
                  variant="quiet"
                />
              }
            />
          }
        >
          <Folder aria-hidden="true" className="size-3 shrink-0 @max-md/topbar:size-3.5" />
          <bdi className="truncate @max-md/topbar:hidden">{label}</bdi>
        </TooltipTrigger>
        <TooltipContent side="bottom">
          <bdi className="wrap-anywhere">{cwd}</bdi>
        </TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="start">
        {onOpen ? (
          <DropdownMenuItem onClick={onOpen}>
            <FolderOpen aria-hidden="true" />
            {m.terminal_open_in_files({}, { locale })}
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem onClick={onCopy}>
          <Copy aria-hidden="true" />
          {m.terminal_copy_directory({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
