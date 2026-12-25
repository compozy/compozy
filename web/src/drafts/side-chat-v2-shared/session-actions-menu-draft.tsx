import { useLocale } from "@compozy/i18n/react";
import { Check, FileDiff, History, Info, MessagesSquare, Square } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
  StateGlyph,
  TopbarOverflowIcon,
} from "@compozy/ui";

import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { sideChatPanelToggle } from "@/systems/session/lib/session-side";

import type { SideChatWorkspace } from "./hooks/use-side-chat-workspace";
import { summarizeSideChats } from "./workspace-helpers";

function SideChatsStatusIndicator({
  attention,
  runningCount,
  unreadCount,
}: {
  attention: boolean;
  runningCount: number;
  unreadCount: number;
}) {
  if (attention) return <StateGlyph label="Needs attention" size="sm" state="attention" />;
  if (runningCount > 0) return <StateGlyph label="Working" size="sm" state="running" />;
  if (unreadCount > 0) {
    return (
      <span aria-label="Unread reply" className="size-1.5 rounded-full bg-accent" role="img" />
    );
  }
  return null;
}

/**
 * S9 Updated `More session actions` menu (`session-actions-menu.tsx`):
 * Reflects open count, running, unread, and side+subagent attention on both the menu entry
 * and the closed trigger indicator.
 */
export function SessionActionsMenuDraft({
  workspace,
  viewer,
}: {
  workspace: SideChatWorkspace;
  viewer: boolean;
}) {
  const locale = useLocale();
  const stats = summarizeSideChats(workspace);

  return (
    <div className="flex items-center gap-1">
      <SessionPanelToggle
        {...sideChatPanelToggle(locale)}
        attention={stats.attention}
        count={stats.openCount}
        onToggle={() => workspace.setPanelOpen(prev => !prev)}
        open={workspace.panelOpen}
        shortcut="⌘⌥S"
      />
      <DropdownMenu open={workspace.moreActionsOpen} onOpenChange={workspace.setMoreActionsOpen}>
        <DropdownMenuTrigger
          render={
            <Button
              aria-description={stats.attention ? "Needs attention" : undefined}
              aria-label="More session actions"
              className="relative"
              data-testid="session-actions-trigger"
              size="icon-sm"
              type="button"
              variant="quiet"
            />
          }
        >
          <TopbarOverflowIcon aria-hidden="true" />
          {stats.attention ? (
            <span
              aria-hidden="true"
              className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-attn"
              data-testid="session-actions-attention-dot"
            />
          ) : null}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" aria-label="Session actions" className="w-64">
          <DropdownMenuGroup>
            <DropdownMenuLabel>Session</DropdownMenuLabel>
            <DropdownMenuItem>
              <FileDiff aria-hidden="true" />
              Changes
            </DropdownMenuItem>
            <DropdownMenuItem
              data-state={workspace.panelOpen ? "open" : "closed"}
              data-testid="session-side-toggle-menu-item"
              onClick={() => workspace.setPanelOpen(prev => !prev)}
            >
              <MessagesSquare aria-hidden="true" />
              <span>Side chats</span>
              <span className="ml-auto flex items-center gap-1.5">
                <SideChatsStatusIndicator
                  attention={stats.attention}
                  runningCount={stats.runningCount}
                  unreadCount={stats.unreadCount}
                />
                {stats.openCount > 0 ? (
                  <span className="font-mono text-micro text-muted-foreground tabular-nums">
                    {stats.openCount}
                  </span>
                ) : null}
                {workspace.panelOpen ? <Check aria-hidden="true" className="size-3.5" /> : null}
              </span>
              <DropdownMenuShortcut>⌘⌥S</DropdownMenuShortcut>
            </DropdownMenuItem>
            <DropdownMenuItem>
              <History aria-hidden="true" />
              Context
            </DropdownMenuItem>
            <DropdownMenuItem>
              <Info aria-hidden="true" />
              Session details
            </DropdownMenuItem>
          </DropdownMenuGroup>
          {!viewer ? (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem>
                <Square aria-hidden="true" className="size-3" />
                Stop session
              </DropdownMenuItem>
            </>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
