import { ConfirmDialog } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";
import { use, useState, type ReactNode } from "react";

import type { StreamEventSource } from "@/lib/ticketed-event-source";

import { extensionAssetUrl, type PanelScope } from "../adapters/session-panels-api";
import type { UsePanelActionsResult } from "../hooks/use-panel-actions";
import { usePanelFocusTab } from "../hooks/use-panel-focus-tab";
import { usePanelHostSession } from "../hooks/use-panel-host-session";
import { panelSignalTone } from "../lib/panel-format";
import { FEED_RANGE_PAGE } from "../lib/panel-feed";
import { PANEL_TAB_SELECT_HANDLER, type PanelPhase } from "../lib/panel-session";
import {
  PANEL_HOST_CAPABILITIES,
  type PanelBlock,
  type PanelDescriptor,
  type PanelTab,
} from "../types";
import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { MemberRoster } from "./blocks/member-roster";
import { SUPPORTED_PANEL_BLOCKS } from "./blocks/panel-block-registry";
import { PanelBlockList, PanelBlockView } from "./blocks/panel-block-view";
import { PanelBlockBoundary } from "./blocks/panel-block-states";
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
  attachmentToken: string;
  /** The tab stored for this panel in the session's right region. */
  activeTab?: string;
  onSelectTab: (tab: string) => void;
  onClose: () => void;
  eventSourceFactory?: (url: string) => StreamEventSource;
}

const CRASHED_TABS_CLASS =
  "[&_[data-slot=session-panel-tabs]]:pointer-events-none [&_[data-slot=session-panel-tabs]]:opacity-45";

/** The stored tab when the tree still has it, else the first root tab. */
function currentTabOf(tabs: readonly PanelTab[], activeTab: string | undefined) {
  return tabs.find(tab => tab.id === activeTab) ?? tabs[0];
}

/** Off the first tab, the header block condenses to one row. */
function headerCondensedFor(tabs: readonly PanelTab[], currentTab: PanelTab | undefined): boolean {
  return tabs.length > 0 && currentTab !== undefined && currentTab.id !== tabs[0]?.id;
}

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

/**
 * One open extension panel (US-029, US-032, US-033): the view session, the host states, the
 * block tree through the registry, and the host-drawn action confirmation.
 */
export function SessionPanelHost({
  scope,
  descriptor,
  attachmentToken,
  activeTab,
  onSelectTab,
  onClose,
  eventSourceFactory,
}: SessionPanelHostProps) {
  const links = use(SessionPanelLinksContext);
  const [feedCitation, setFeedCitation] = useState<PanelBlockHost["feedCitation"]>();
  const { connection, actions } = usePanelHostSession({
    scope,
    panelId: descriptor.id,
    attachmentToken,
    blocks: SUPPORTED_PANEL_BLOCKS,
    eventSourceFactory,
    healthy: descriptor.healthy,
  });
  usePanelFocusTab(connection.store, onSelectTab);
  const { state } = connection;
  const revision = state.snapshot?.revision;

  const tree = state.snapshot?.tree;
  const tabs = tree?.tabs ?? [];
  const currentTab = currentTabOf(tabs, activeTab);
  const focusTab = tree?.focus?.tab;
  const focusRef = tree?.focus?.ref;
  const selectTab = (tab: string) => {
    setFeedCitation(undefined);
    onSelectTab(tab);
    connection.sendEvent(PANEL_TAB_SELECT_HANDLER, [tab]);
  };

  const focusFeed =
    currentTab?.id === focusTab
      ? currentTab?.blocks.find(block => block.type === "feed")?.id
      : undefined;
  const host: PanelBlockHost = {
    extensionName: descriptor.extension,
    workspaceId: scope.workspaceId,
    actions: actions.store,
    runAction: actions.run,
    renderBlocks: (blocks: readonly PanelBlock[] | undefined) => <PanelBlockList blocks={blocks} />,
    headerCondensed: headerCondensedFor(tabs, currentTab),
    feedCitation: focusFeed && focusRef ? { block: focusFeed, number: focusRef } : feedCitation,
    onTabLink: (id, ref) => {
      const tab = tabs.find(tab => tab.id === id);
      if (!tab) return undefined;
      const block = tab.blocks.find(block => block.type === "feed")?.id;
      const number = Number(ref);
      if (!block || !Number.isSafeInteger(number) || number <= 0) return () => selectTab(id);
      return () => {
        setFeedCitation({ block, number });
        onSelectTab(id);
        connection.sendEvent("range", [
          {
            block,
            first: number,
            last: Math.min(number + FEED_RANGE_PAGE - 1, Number.MAX_SAFE_INTEGER),
            citation: true,
          },
        ]);
      };
    },
    onOpenSession: links.onOpenSession,
    sendEvent: connection.sendEvent,
    assetUrl: (asset, attempt) => extensionAssetUrl(scope, descriptor.extension, asset, attempt),
  };

  const frame = {
    title: descriptor.title,
    icon: descriptor.icon,
    onClose,
  };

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
  const showMembers = descriptor.extension === "swarm" && currentTab?.id === "members";
  const body = (
    <div className="flex min-w-0 flex-1 flex-col gap-3 px-4 py-3" data-revision={revision}>
      {currentTab && showMembers ? (
        <PanelBlockBoundary blockType="list" key={tree.header?.id}>
          <MemberRoster blocks={currentTab.blocks} />
        </PanelBlockBoundary>
      ) : null}
      {currentTab && !showMembers ? (
        <PanelBlockList
          blocks={currentTab.blocks}
          key={`${tree.header?.id ?? ""}:${currentTab.id}:${focusFeed ? focusRef : ""}`}
        />
      ) : null}
      <PanelBlockList blocks={tree.blocks} />
    </div>
  );
  return (
    <PanelBlockHostContext value={host}>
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
        onTabChange={selectTab}
        tabs={frameTabs(tabs)}
        titleAccessory={state.phase === "reconnecting" ? <PanelReconnectingCue /> : undefined}
      >
        {crashed ? <PanelDimmed>{body}</PanelDimmed> : body}
      </SessionPanelFrame>
      <PanelActionConfirm actions={actions} />
    </PanelBlockHostContext>
  );
}
