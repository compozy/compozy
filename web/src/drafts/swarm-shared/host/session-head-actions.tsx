/**
 * Generic session window head right-side actions (`_uiux.md` §S1):
 * Changes, Side chats, sorted extension panels, Sidebar, Inspector.
 * In narrow windows, collapses panel toggles into an accessible overflow menu
 * keeping any collapsed attention signal visible on the trigger.
 */
import {
  Check,
  FileDiff,
  MessagesSquare,
  MoreHorizontal,
  PanelLeft,
  PanelRight,
} from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
  StateGlyph,
  cn,
} from "@compozy/ui";

import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { SIDE_CHAT_PANEL_TOGGLE } from "@/systems/session/lib/session-side";

import { ExtensionPanelToggle } from "./extension-panel-toggle";
import {
  sortExtensionPanels,
  type ExtensionPanelSpec,
  type RightRegionActivePanel,
} from "./host-model";

export interface SessionHeadActionsProps {
  extensionPanels: readonly ExtensionPanelSpec[];
  activeRightPanel: RightRegionActivePanel;
  onToggleRightPanel: (panelId: RightRegionActivePanel) => void;
  sideChatsCount?: number;
  sideChatsAttention?: boolean;
  sideChatsOpen?: boolean;
  onToggleSideChats?: () => void;
  railOpen?: boolean;
  onToggleRail?: () => void;
  inspectorOpen?: boolean;
  onToggleInspector?: () => void;
  /** Collapses panel toggles under the existing narrow-head overflow rule. */
  narrowMode?: boolean;
  defaultOverflowOpen?: boolean;
}

function NarrowOverflowMenu({
  sortedPanels,
  activeRightPanel,
  onToggleRightPanel,
  sideChatsCount,
  sideChatsAttention,
  sideChatsOpen,
  onToggleSideChats,
  railOpen,
  onToggleRail,
  inspectorOpen,
  onToggleInspector,
  defaultOpen,
}: {
  sortedPanels: readonly ExtensionPanelSpec[];
  activeRightPanel: RightRegionActivePanel;
  onToggleRightPanel: (panelId: RightRegionActivePanel) => void;
  sideChatsCount: number;
  sideChatsAttention: boolean;
  sideChatsOpen: boolean;
  onToggleSideChats?: () => void;
  railOpen: boolean;
  onToggleRail?: () => void;
  inspectorOpen: boolean;
  onToggleInspector?: () => void;
  defaultOpen?: boolean;
}) {
  const hasCollapsedAttention =
    sideChatsAttention || sortedPanels.some(panel => Boolean(panel.attention));

  return (
    <DropdownMenu defaultOpen={defaultOpen}>
      <DropdownMenuTrigger
        aria-label={hasCollapsedAttention ? "Session panels, needs you" : "Session panels"}
        data-testid="session-head-overflow-trigger"
        render={
          <Button
            className="gap-1"
            size={hasCollapsedAttention ? "sm" : "icon-sm"}
            type="button"
            variant="quiet"
          />
        }
      >
        <MoreHorizontal aria-hidden="true" className="size-4" />
        {hasCollapsedAttention ? (
          <StateGlyph aria-hidden="true" size="sm" state="attention" />
        ) : null}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-56">
        <DropdownMenuItem
          onClick={() => onToggleRightPanel(activeRightPanel === "review" ? "none" : "review")}
        >
          <FileDiff aria-hidden="true" className="size-3.5" />
          <span className="flex-1">Changes</span>
          {activeRightPanel === "review" ? <Check aria-hidden="true" className="size-3.5" /> : null}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => onToggleSideChats?.()}>
          <MessagesSquare aria-hidden="true" className="size-3.5" />
          <span className="flex-1">Side chats</span>
          {sideChatsCount > 0 ? (
            <span className="text-micro text-subtle tabular-nums">{sideChatsCount}</span>
          ) : null}
          {sideChatsAttention ? <StateGlyph size="sm" state="attention" /> : null}
          {sideChatsOpen ? <Check aria-hidden="true" className="size-3.5" /> : null}
          <DropdownMenuShortcut>⌘⌥S</DropdownMenuShortcut>
        </DropdownMenuItem>

        {sortedPanels.length > 0 ? <DropdownMenuSeparator /> : null}

        {sortedPanels.map(panel => {
          const IconComp = panel.icon;
          const isOpen = activeRightPanel === panel.id;
          return (
            <DropdownMenuItem
              key={panel.id}
              onClick={() => onToggleRightPanel(isOpen ? "none" : panel.id)}
            >
              <IconComp
                aria-hidden="true"
                className={cn("size-3.5", isOpen && "text-brand-strong")}
              />
              <span className="min-w-0 flex-1 truncate">{panel.title}</span>
              {panel.count && panel.count > 0 ? (
                <span className="text-micro text-subtle tabular-nums">
                  {panel.count > 99 ? "99+" : panel.count}
                </span>
              ) : null}
              {panel.attention ? <StateGlyph size="sm" state="attention" /> : null}
              {isOpen ? <Check aria-hidden="true" className="size-3.5 text-brand-strong" /> : null}
              {panel.shortcut ? (
                <DropdownMenuShortcut>{panel.shortcut}</DropdownMenuShortcut>
              ) : null}
            </DropdownMenuItem>
          );
        })}

        <DropdownMenuSeparator />

        <DropdownMenuItem onClick={() => onToggleRail?.()}>
          <PanelLeft aria-hidden="true" className="size-3.5" />
          <span className="flex-1">
            {railOpen ? "Hide sessions sidebar" : "Show sessions sidebar"}
          </span>
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => onToggleInspector?.()}>
          <PanelRight aria-hidden="true" className="size-3.5" />
          <span className="flex-1">
            {inspectorOpen ? "Hide context sidebar" : "Show context sidebar"}
          </span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function SessionHeadActions({
  extensionPanels,
  activeRightPanel,
  onToggleRightPanel,
  sideChatsCount = 0,
  sideChatsAttention = false,
  sideChatsOpen = false,
  onToggleSideChats,
  railOpen = true,
  onToggleRail,
  inspectorOpen = false,
  onToggleInspector,
  narrowMode = false,
  defaultOverflowOpen = false,
}: SessionHeadActionsProps) {
  const sortedPanels = sortExtensionPanels(extensionPanels);

  if (narrowMode) {
    return (
      <NarrowOverflowMenu
        activeRightPanel={activeRightPanel}
        defaultOpen={defaultOverflowOpen}
        inspectorOpen={inspectorOpen}
        onToggleInspector={onToggleInspector}
        onToggleRail={onToggleRail}
        onToggleRightPanel={onToggleRightPanel}
        onToggleSideChats={onToggleSideChats}
        railOpen={railOpen}
        sideChatsAttention={sideChatsAttention}
        sideChatsCount={sideChatsCount}
        sideChatsOpen={sideChatsOpen}
        sortedPanels={sortedPanels}
      />
    );
  }

  return (
    <>
      <SessionPanelToggle
        onToggle={() => onToggleRightPanel(activeRightPanel === "review" ? "none" : "review")}
        open={activeRightPanel === "review"}
        panel="review"
      />
      <SessionPanelToggle
        {...SIDE_CHAT_PANEL_TOGGLE}
        attention={sideChatsAttention}
        count={sideChatsCount}
        onToggle={() => onToggleSideChats?.()}
        open={sideChatsOpen}
        shortcut="⌘⌥S"
      />
      {sortedPanels.map(panel => {
        const isOpen = activeRightPanel === panel.id;
        return (
          <ExtensionPanelToggle
            attention={Boolean(panel.attention)}
            count={panel.count ?? 0}
            defaultTooltipOpen={panel.defaultTooltipOpen}
            icon={panel.icon}
            key={panel.id}
            name={panel.title}
            onToggle={() => onToggleRightPanel(isOpen ? "none" : panel.id)}
            open={isOpen}
            shortcut={panel.shortcut}
            testId={`session-panel-toggle-${panel.id}`}
            unhealthyReason={panel.unhealthyReason}
          />
        );
      })}
      <SessionPanelToggle onToggle={() => onToggleRail?.()} open={railOpen} panel="sidebar" />
      <SessionPanelToggle
        onToggle={() => onToggleInspector?.()}
        open={inspectorOpen}
        panel="inspector"
      />
    </>
  );
}
