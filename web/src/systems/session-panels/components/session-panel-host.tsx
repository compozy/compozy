import { cn, ConfirmDialog } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";
import { use, type ReactNode } from "react";

import type { StreamEventSource } from "@/lib/ticketed-event-source";

import type { PanelScope } from "../adapters/session-panels-api";
import type { PanelAttachmentSource } from "../hooks/use-panel-connection";
import type { UsePanelActionsResult } from "../hooks/use-panel-actions";
import { usePanelHostView } from "../hooks/use-panel-host-view";
import { panelSignalTone } from "../lib/panel-format";
import { hasRosterList } from "../lib/panel-member-roster";
import { hasPanelVisualizations } from "../lib/panel-tree";
import type { PanelPhase } from "../lib/panel-session";
import {
  PANEL_HOST_CAPABILITIES,
  type PanelBlock,
  type PanelDescriptor,
  type PanelTab,
  type PanelTree,
} from "../types";
import { PanelBlockHostContext } from "../contexts/panel-block-context";
import { MemberRoster } from "./blocks/member-roster";
import { SUPPORTED_PANEL_BLOCKS } from "./blocks/panel-block-registry";
import { PanelBlockList, PanelBlockView } from "./blocks/panel-block-view";
import { PanelBlockBoundary } from "./blocks/panel-block-states";
import { WorkViewsContext } from "./overview/work-views";
import { SessionPanelFrame } from "./session-panel-frame";
import { SessionPanelLinksContext } from "./session-panel-links";
import {
  PanelBlockedState,
  PanelCrashBand,
  PanelDimmed,
  PanelOpeningSkeleton,
  PanelReconnectingCue,
} from "./session-panel-states";

const BLOCKED_PHASES: ReadonlySet<PanelPhase> = new Set([
  "timeout",
  "mismatch",
  "missing",
  "unavailable",
]);

function blockedPhase(phase: PanelPhase): "timeout" | "mismatch" | "missing" | "unavailable" {
  return phase === "timeout" || phase === "mismatch" || phase === "missing" ? phase : "unavailable";
}

export interface SessionPanelHostProps {
  scope: PanelScope;
  descriptor: PanelDescriptor;
  attachment: PanelAttachmentSource;
  /** The tab stored for this panel in the session's right region. */
  activeTab?: string;
  onSelectTab: (tab: string) => void;
  onClose: () => void;
  eventSourceFactory?: (url: string) => StreamEventSource;
}

const CRASHED_TABS_CLASS =
  "[&_[data-slot=session-panel-tabs]]:pointer-events-none [&_[data-slot=session-panel-tabs]]:opacity-45";

function frameTabs(tabs: readonly PanelTab[]) {
  return tabs.map(tab => ({ value: tab.id, label: tab.title, count: tab.badge ?? undefined }));
}

/** A crashed panel shows the crash band above its dimmed header. */
function PanelHeaderSlot({
  header,
  crashed,
  extensionName,
  onRetry,
}: {
  header: ReactNode;
  crashed: boolean;
  extensionName: string;
  onRetry: () => void;
}) {
  if (!crashed) return header;
  return (
    <>
      <PanelCrashBand extensionName={extensionName} onRetry={onRetry} />
      {header ? <PanelDimmed>{header}</PanelDimmed> : null}
    </>
  );
}

/** The host-drawn confirmation for an action that asks before it runs. */
function PanelActionConfirm({ actions }: { actions: UsePanelActionsResult }) {
  const confirming = useSelector(actions.store, snapshot => snapshot.context.confirming);
  const confirm = confirming?.action.confirm;
  if (!confirming || !confirm) return null;
  return (
    <ConfirmDialog
      cancelLabel="Cancel"
      confirmLabel={confirm.action_label}
      description={confirm.body}
      onConfirm={actions.confirm}
      onOpenChange={open => {
        if (!open) actions.cancelConfirm();
      }}
      open
      title={confirm.title}
      tone={panelSignalTone(confirming.action.tone) === "danger" ? "destructive" : "neutral"}
    />
  );
}

function renderPanelBlocks(blocks: readonly PanelBlock[] | undefined) {
  return <PanelBlockList blocks={blocks} />;
}

/**
 * The panel body: the tab on screen, then the tree's root blocks. A tab whose list sets the
 * `roster` hint draws its lists as a roster with list and grid views; the extension name never
 * selects a presentation (ADR-001 decision 5, ADR-006). Pure, so stories draw a fixture tree.
 */
export function PanelHostBody({
  tree,
  currentTab,
  citationKey,
  revision,
}: {
  revision: string | undefined;
  tree: PanelTree;
  currentTab: PanelTab | undefined;
  citationKey: string | number | undefined;
}) {
  const views = use(WorkViewsContext);
  // Only a dedicated feed owns the scroll. Mixed block trees keep their natural height.
  const feedPane =
    views &&
    !tree.blocks?.length &&
    currentTab?.blocks[0]?.type === "feed" &&
    (currentTab.blocks.length === 1 ||
      (currentTab.blocks.length === 2 && currentTab.blocks[1]?.type === "composer"));
  // The feed cancels the standard body gutters. Only assignment overviews need extra room.
  const workOverview =
    views &&
    currentTab?.id === "overview" &&
    currentTab.blocks.some(block => block.type === "section" && block.id === "assignments") &&
    !currentTab.blocks.some(block => block.type === "feed");
  const showMembers = currentTab ? hasRosterList(currentTab.blocks) : false;
  // A tab of rich visualizations reads as a story: a larger sentence, wider padding, 28 px
  // sections and no dividers (`_uiux.md` density calibration). The blocks decide, never the name.
  const story = currentTab ? hasPanelVisualizations(currentTab.blocks) : false;
  return (
    <div
      className={cn(
        "flex min-w-0 flex-1 flex-col",
        feedPane && "min-h-0 [&>[data-slot=panel-composer-block]]:shrink-0",
        story
          ? "@container/panel-body gap-7 px-4 py-5 @min-[26rem]/panel-body:px-6 [&>[data-slot=panel-text-block]:first-child_span]:text-body"
          : "gap-3 px-4 py-3",
        workOverview &&
          !story &&
          "gap-5 py-4 @min-[30rem]/work-panel:px-6 [&>[data-slot=panel-text-block]>span]:text-meta [&>[data-slot=panel-text-block]>span]:text-muted-foreground"
      )}
      data-density={story ? "story" : undefined}
      data-revision={revision}
    >
      {currentTab && showMembers ? (
        <PanelBlockBoundary blockType="list" key={tree.header?.id}>
          <MemberRoster blocks={currentTab.blocks} />
        </PanelBlockBoundary>
      ) : null}
      {currentTab && !showMembers ? (
        <PanelBlockList
          blocks={currentTab.blocks}
          key={`${tree.header?.id ?? ""}:${currentTab.id}:${citationKey}`}
        />
      ) : null}
      <PanelBlockList blocks={tree.blocks} />
    </div>
  );
}

/**
 * One open extension panel (US-029, US-032, US-033): the view session, the host states, the
 * block tree through the registry, and the host-drawn action confirmation.
 */
export function SessionPanelHost({ onClose, ...props }: SessionPanelHostProps) {
  const links = use(SessionPanelLinksContext);
  const { descriptor } = props;
  const view = usePanelHostView({
    ...props,
    blocks: SUPPORTED_PANEL_BLOCKS,
    renderBlocks: renderPanelBlocks,
    onOpenSession: links.onOpenSession,
  });
  const { connection, tree, currentTab } = view;
  const { state } = connection;
  const frame = { title: descriptor.title, icon: descriptor.icon, onClose };

  if (state.phase === "opening") {
    return (
      <SessionPanelFrame {...frame}>
        <PanelOpeningSkeleton title={descriptor.title} />
      </SessionPanelFrame>
    );
  }
  if (!tree || BLOCKED_PHASES.has(state.phase)) {
    return (
      <SessionPanelFrame {...frame}>
        <PanelBlockedState
          extensionName={descriptor.extension}
          failure={state.failure}
          hostSupports={[...SUPPORTED_PANEL_BLOCKS, ...PANEL_HOST_CAPABILITIES]}
          missing={state.missing}
          onRetry={connection.retry}
          phase={blockedPhase(state.phase)}
          title={descriptor.title}
        />
      </SessionPanelFrame>
    );
  }

  const crashed = state.phase === "crashed";
  const body = (
    <PanelHostBody
      citationKey={view.citationKey}
      currentTab={currentTab}
      revision={state.snapshot?.revision}
      tree={tree}
    />
  );
  return (
    <PanelBlockHostContext value={view.host}>
      <SessionPanelFrame
        {...frame}
        activeTab={currentTab?.id}
        className={crashed ? CRASHED_TABS_CLASS : undefined}
        header={
          // The frame draws its header strip only when the slot has content.
          crashed || tree.header ? (
            <PanelHeaderSlot
              crashed={crashed}
              extensionName={descriptor.extension}
              header={tree.header ? <PanelBlockView block={tree.header} /> : null}
              onRetry={connection.retry}
            />
          ) : null
        }
        onTabChange={view.selectTab}
        tabs={frameTabs(view.tabs)}
        titleAccessory={state.phase === "reconnecting" ? <PanelReconnectingCue /> : undefined}
      >
        {crashed ? <PanelDimmed>{body}</PanelDimmed> : body}
      </SessionPanelFrame>
      <PanelActionConfirm actions={view.actions} />
    </PanelBlockHostContext>
  );
}
