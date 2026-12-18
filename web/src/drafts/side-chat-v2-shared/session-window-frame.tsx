import { MessageSquare } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { StateGlyph, type TopbarSlotValue } from "@compozy/ui";

import { DraftShell } from "@/drafts/always-on-agents-shared/draft-shell";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { MAIN_PROJECT_NAME, MAIN_SESSION_TITLE } from "./fixtures";
import { useSideChatHotkeys } from "./hooks/use-side-chat-hotkeys";
import { MainSessionComposer } from "./main-session-composer";
import { MainSessionTranscript } from "./main-session-transcript";
import { SessionActionsMenuDraft } from "./session-actions-menu-draft";
import { SideChatDrawer } from "./side-chat-drawer";
import type { SideChatWorkspace } from "./hooks/use-side-chat-workspace";
import { summarizeSideChats } from "./workspace-helpers";

const MIN_DRAWER_WIDTH = 360;
const MAX_DRAWER_WIDTH = 640;

function clampWidth(width: number): number {
  return Math.min(MAX_DRAWER_WIDTH, Math.max(MIN_DRAWER_WIDTH, width));
}

function DrawerResizeHandle({
  width,
  onResize,
}: {
  width: number;
  onResize: (next: number) => void;
}) {
  return (
    <div
      aria-label="Resize side chat panel"
      aria-orientation="vertical"
      aria-valuemax={MAX_DRAWER_WIDTH}
      aria-valuemin={MIN_DRAWER_WIDTH}
      aria-valuenow={width}
      className="w-1 cursor-col-resize bg-transparent transition-colors outline-none hover:bg-accent/40 focus-visible:bg-accent/60"
      onKeyDown={event => {
        if (event.key === "ArrowLeft") {
          event.preventDefault();
          onResize(clampWidth(width + 24));
        } else if (event.key === "ArrowRight") {
          event.preventDefault();
          onResize(clampWidth(width - 24));
        }
      }}
      onMouseDown={downEvent => {
        downEvent.preventDefault();
        const startX = downEvent.clientX;
        const startWidth = width;
        const onMove = (moveEvent: MouseEvent) => {
          onResize(clampWidth(startWidth + (startX - moveEvent.clientX)));
        };
        const onUp = () => {
          window.removeEventListener("mousemove", onMove);
          window.removeEventListener("mouseup", onUp);
        };
        window.addEventListener("mousemove", onMove);
        window.addEventListener("mouseup", onUp);
      }}
      role="separator"
      tabIndex={0}
    />
  );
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
  const [drawerWidth, setDrawerWidth] = useState(() => 460);
  useSideChatHotkeys(workspace);

  const stats = summarizeSideChats(workspace);
  const mainWorking = workspace.mainStatusKind === "working";
  const topbar: TopbarSlotValue = {
    actions: <SessionActionsMenuDraft viewer={viewer} workspace={workspace} />,
  };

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
            <MainSessionTranscript
              mainReadOnly={workspace.mainReadOnly}
              mainWorking={mainWorking}
              onAskInSideChat={workspace.askExcerptInSideChat}
              showSelectionToolbar={showSelectionToolbar}
              viewer={viewer}
            />
            <MainSessionComposer
              showBtwCommandHint={showBtwCommandHint}
              viewer={viewer}
              workspace={workspace}
            />
          </div>

          {workspace.panelOpen ? (
            <div className="relative flex h-full max-w-full shrink-0">
              <DrawerResizeHandle onResize={setDrawerWidth} width={drawerWidth} />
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
