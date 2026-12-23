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
  return (
    <Pill
      aria-label={indicator.label}
      data-testid="terminal-activity"
      form={indicator.kind === "input" ? "tint" : "plain"}
      size="sm"
      tone={indicator.kind === "running" ? "neutral" : "attn"}
    >
      {indicator.kind === "bell" ? (
        <Bell aria-hidden="true" className="size-3" />
      ) : (
        <StateGlyph size="sm" state={indicator.state} />
      )}
      {named && indicator.kind === "running" ? null : (
        <span className="max-w-32 truncate">{indicator.command ?? indicator.label}</span>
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
                  className="min-w-0 max-w-48 shrink font-mono text-eyebrow text-subtle"
                  data-testid="terminal-directory"
                  size="sm"
                  type="button"
                  variant="quiet"
                />
              }
            />
          }
        >
          <Folder aria-hidden="true" className="size-3 shrink-0" />
          <bdi className="truncate">{label}</bdi>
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
