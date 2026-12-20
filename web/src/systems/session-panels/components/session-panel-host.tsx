import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { cn, ConfirmDialog } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";
import { use, type ReactNode } from "react";

import { isRemoteComputerId } from "@/lib/computer-scope";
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
import { MemberInspectorHost } from "./overview/member-inspector-host";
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
  const locale = useLocale();

  const confirming = useSelector(actions.store, snapshot => snapshot.context.confirming);
  const confirm = confirming?.action.confirm;
  if (!confirming || !confirm) return null;
  return (
    <ConfirmDialog
      cancelLabel={m.panels_cancel({}, { locale })}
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

/** Only the dedicated feed owns the scroll. Mixed block trees keep their natural height. */
function workBodyLayout(tree: PanelTree, tab: PanelTab | undefined) {
  if (!tab) return "standard";
  const { blocks } = tab;
  if (!tree.blocks?.length && blocks[0]?.type === "feed") {
    if (blocks.length === 1 || (blocks.length === 2 && blocks[1]?.type === "composer")) {
      return "feed";
    }
  }
  // The feed cancels the standard gutters. Only assignment overviews need extra room.
  if (
    tab.id === "overview" &&
    blocks.some(block => block.type === "section" && block.id === "assignments") &&
    !blocks.some(block => block.type === "feed")
  )
    return "overview";
  return "standard";
}

function CurrentTabBlocks({
  tab,
  headerId,
  citationKey,
}: {
  tab: PanelTab;
  headerId?: string;
  citationKey: string | number | undefined;
}) {
  if (hasRosterList(tab.blocks)) {
    return (
      <PanelBlockBoundary blockType="list" key={headerId}>
        <MemberRoster blocks={tab.blocks} />
      </PanelBlockBoundary>
    );
  }
  return <PanelBlockList blocks={tab.blocks} key={`${headerId ?? ""}:${tab.id}:${citationKey}`} />;
}

/**
 * The block registry and the list's `roster` hint select renderers for every extension
 * (ADR-001 decision 5, ADR-006). The host separately gates local member inspection and
 * run-scoped events on the Swarm panel ID. Stories can render this body from a fixture tree.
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
  const layout = views ? workBodyLayout(tree, currentTab) : "standard";
  // A tab of rich visualizations reads as a story: a larger sentence, wider padding, 28 px
  // sections and no dividers (`_uiux.md` density calibration). The blocks decide, never the name.
  const story = hasPanelVisualizations(currentTab?.blocks);
  return (
    <div
      className={cn(
        "flex min-w-0 flex-1 flex-col",
        layout === "feed" && "min-h-0 [&>[data-slot=panel-composer-block]]:shrink-0",
        story
          ? "@container/panel-body gap-7 px-4 py-5 @min-[26rem]/panel-body:px-6 [&>[data-slot=panel-text-block]:first-child_span]:text-body"
          : "gap-3 px-4 py-3",
        layout === "overview" &&
          !story &&
          "gap-5 py-4 @min-[30rem]/work-panel:px-6 [&>[data-slot=panel-text-block]>span]:text-meta [&>[data-slot=panel-text-block]>span]:text-muted-foreground"
      )}
      data-density={story ? "story" : undefined}
      data-panel-layout={layout}
      data-revision={revision}
    >
      {currentTab ? (
        <CurrentTabBlocks tab={currentTab} headerId={tree.header?.id} citationKey={citationKey} />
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
  const content = (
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
  );
  // Session activity is private to this panel. Matching another extension's tab IDs
  // or roster hint must never grant it access to the inspector.
  const scope = props.scope;
  // A remote panel has no client attachment: the remote daemon binds its view to this device.
  const remote = isRemoteComputerId(scope.computerId);
  return (
    <PanelBlockHostContext value={view.host}>
      {view.isSwarm ? (
        <MemberInspectorHost
          scope={scope}
          swarmId={tree.header?.id}
          viewSession={
            state.phase === "open" && (remote || props.attachment.current)
              ? connection.viewSession
              : undefined
          }
          tabs={view.tabs}
        >
          {content}
        </MemberInspectorHost>
      ) : (
        content
      )}
      <PanelActionConfirm actions={view.actions} />
    </PanelBlockHostContext>
  );
}
