import { ConfirmDialog } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";
import { use, useEffect, useEffectEvent } from "react";

import type { StreamEventSource } from "@/lib/ticketed-event-source";

import { panelAssetURL, type PanelScope } from "../adapters/session-panels-api";
import { usePanelActions } from "../hooks/use-panel-actions";
import { usePanelConnection } from "../hooks/use-panel-connection";
import { panelSignalTone } from "../lib/panel-format";
import type { PanelPhase } from "../lib/panel-session";
import { PANEL_HOST_CAPABILITIES, type PanelBlock, type PanelDescriptor } from "../types";
import { PanelBlockHostContext, type PanelBlockHost } from "./blocks/panel-block-context";
import { SUPPORTED_PANEL_BLOCKS } from "./blocks/panel-block-registry";
import { PanelBlockList, PanelBlockView } from "./blocks/panel-block-view";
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

/** The program event that tells the panel which root tab the operator chose. */
export const PANEL_TAB_SELECT_HANDLER = "tab.select";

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
  const connection = usePanelConnection({
    scope,
    panelId: descriptor.id,
    attachmentToken,
    blocks: SUPPORTED_PANEL_BLOCKS,
    eventSourceFactory,
  });
  const { state } = connection;
  const actions = usePanelActions({
    scope,
    panelId: descriptor.id,
    revision: () => connection.store.getSnapshot().context.snapshot?.revision ?? null,
    onStale: connection.reload,
  });
  const confirming = useSelector(actions.store, snapshot => snapshot.context.confirming);
  const revision = state.snapshot?.revision;

  // A new tree carries new bindings: a denial or an error of the old revision no longer holds.
  useEffect(() => {
    actions.store.trigger.reset();
  }, [actions.store, revision]);

  // The extension came back after a crash: reconnect without the operator's Retry.
  const recover = useEffectEvent(() => {
    if (connection.store.getSnapshot().context.phase === "crashed") connection.retry();
  });
  useEffect(() => {
    if (descriptor.healthy) recover();
  }, [descriptor.healthy]);

  const tree = state.snapshot?.tree;
  const tabs = tree?.tabs ?? [];
  const currentTab = tabs.find(tab => tab.id === activeTab) ?? tabs[0];
  const selectTab = (tab: string) => {
    onSelectTab(tab);
    connection.sendEvent(PANEL_TAB_SELECT_HANDLER, [tab]);
  };

  const host: PanelBlockHost = {
    extensionName: descriptor.extension,
    workspaceId: scope.workspaceId,
    actions: actions.store,
    runAction: actions.run,
    renderBlocks: (blocks: readonly PanelBlock[] | undefined) => <PanelBlockList blocks={blocks} />,
    headerCondensed: tabs.length > 0 && currentTab !== undefined && currentTab.id !== tabs[0]?.id,
    onOpenSession: links.onOpenSession,
    sendEvent: connection.sendEvent,
    assetUrl: asset => panelAssetURL(scope, descriptor.extension, asset),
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
  const header = tree.header ? <PanelBlockView block={tree.header} /> : null;
  const body = (
    <div className="flex min-w-0 flex-1 flex-col gap-3 px-4 py-3" data-revision={revision}>
      {currentTab ? <PanelBlockList blocks={currentTab.blocks} /> : null}
      <PanelBlockList blocks={tree.blocks} />
    </div>
  );
  return (
    <PanelBlockHostContext value={host}>
      <SessionPanelFrame
        {...frame}
        activeTab={currentTab?.id}
        className={
          crashed
            ? "[&_[data-slot=session-panel-tabs]]:pointer-events-none [&_[data-slot=session-panel-tabs]]:opacity-45"
            : undefined
        }
        header={
          crashed ? (
            <>
              <PanelCrashBand extensionName={descriptor.extension} onRetry={connection.retry} />
              {header ? <PanelDimmed>{header}</PanelDimmed> : null}
            </>
          ) : (
            header
          )
        }
        onTabChange={selectTab}
        tabs={tabs.map(tab => ({ value: tab.id, label: tab.title, count: tab.badge ?? undefined }))}
        titleAccessory={state.phase === "reconnecting" ? <PanelReconnectingCue /> : undefined}
      >
        {crashed ? <PanelDimmed>{body}</PanelDimmed> : body}
      </SessionPanelFrame>
      {confirming?.action.confirm ? (
        <ConfirmDialog
          cancelLabel="Cancel"
          confirmLabel={confirming.action.confirm.action_label}
          description={confirming.action.confirm.body}
          onConfirm={actions.confirm}
          onOpenChange={open => {
            if (!open) actions.cancelConfirm();
          }}
          open
          title={confirming.action.confirm.title}
          tone={panelSignalTone(confirming.action.tone) === "danger" ? "destructive" : "neutral"}
        />
      ) : null}
    </PanelBlockHostContext>
  );
}
