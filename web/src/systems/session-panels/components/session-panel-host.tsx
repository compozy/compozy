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
import { usePanelHostView, type PanelHostView } from "../hooks/use-panel-host-view";
import { panelSignalTone } from "../lib/panel-format";
import { hasRosterList } from "../lib/panel-member-roster";
import { hasPanelVisualizations } from "../lib/panel-tree";
import type { PanelPhase } from "../lib/panel-session";
import { toTeamRun } from "../lib/team-run/to-team-run";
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
import { SessionPanelFrame, type SessionPanelFrameProps } from "./session-panel-frame";
import { SessionPanelLinksContext } from "./session-panel-links";
import {
  PanelBlockedState,
  PanelCrashBand,
  PanelDimmed,
  PanelHeaderSlot,
  PanelOpeningSkeleton,
  PanelReconnectingCue,
} from "./session-panel-states";
import { SwarmPanelScope } from "./swarm-panel-scope";
import { TeamPanelHost } from "./team/team-panel-host";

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

type HostFrame = Pick<
  SessionPanelFrameProps,
  "title" | "icon" | "onClose" | "titleAccessory" | "className"
>;

/** The phases that have no tree to draw: the first open, and a panel that cannot open. */
function PanelWithoutTree({
  descriptor,
  frame,
  view,
}: {
  descriptor: PanelDescriptor;
  frame: HostFrame;
  view: PanelHostView;
}) {
  const { retry, state } = view.connection;
  return (
    <SessionPanelFrame {...frame}>
      {state.phase === "opening" ? (
        <PanelOpeningSkeleton title={descriptor.title} />
      ) : (
        <PanelBlockedState
          extensionName={descriptor.extension}
          failure={state.failure}
          hostSupports={[...SUPPORTED_PANEL_BLOCKS, ...PANEL_HOST_CAPABILITIES]}
          missing={state.missing}
          onRetry={retry}
          phase={blockedPhase(state.phase)}
          title={descriptor.title}
        />
      )}
    </SessionPanelFrame>
  );
}

/** What the two presentations of an open tree share. */
interface OpenPanelProps {
  tree: PanelTree;
  view: PanelHostView;
  frame: HostFrame;
  /** The program stopped. The last tree stays, and it is not active. */
  crash?: ReactNode;
  /** The selected tab in the standard renderer. */
  children: ReactNode;
}

/** The standard presentation: the header block, the tabs and the blocks of the selected tab. */
function StandardPanel({ tree, view, frame, crash, children }: OpenPanelProps) {
  // The frame draws its header strip only when the slot has content.
  const header =
    crash || tree.header ? (
      <PanelHeaderSlot
        crash={crash}
        header={tree.header ? <PanelBlockView block={tree.header} /> : null}
      />
    ) : null;
  return (
    <SessionPanelFrame
      {...frame}
      activeTab={view.currentTab?.id}
      header={header}
      onTabChange={view.selectTab}
      tabs={frameTabs(view.tabs)}
    >
      {crash ? <PanelDimmed>{children}</PanelDimmed> : children}
    </SessionPanelFrame>
  );
}

/** A tree that sets the team presentation draws as a team. Each other tree draws as standard. */
function OpenPanel(props: OpenPanelProps) {
  const { tree, view } = props;
  const { handlers, heldTabs } = view.connection.state;
  const run = toTeamRun(tree, { handlers, cached: heldTabs.tabs });
  return run ? <TeamPanelHost {...props} key={run.id} run={run} /> : <StandardPanel {...props} />;
}

/**
 * Session activity is private to the Swarm panel. Matching another extension's tab IDs
 * or roster hint must never grant it access to the inspector.
 */
function SwarmInspection({
  scope,
  attachment,
  tree,
  view,
  children,
}: Pick<SessionPanelHostProps, "scope" | "attachment"> &
  Pick<OpenPanelProps, "tree" | "view" | "children">) {
  const { state, viewSession } = view.connection;
  // A remote panel has no client attachment: the remote daemon binds its view to this device.
  const attached = isRemoteComputerId(scope.computerId) || Boolean(attachment.current);
  return (
    <SwarmPanelScope scope={scope} swarmId={tree.header?.id}>
      <MemberInspectorHost
        scope={scope}
        swarmId={tree.header?.id}
        tabs={view.tabs}
        viewSession={state.phase === "open" && attached ? viewSession : undefined}
      >
        {children}
      </MemberInspectorHost>
    </SwarmPanelScope>
  );
}

/**
 * One open extension panel (US-029, US-032, US-033): the view session, the host states, the
 * block tree through the registry, and the host-drawn action confirmation.
 */
export function SessionPanelHost({ onClose, ...props }: SessionPanelHostProps) {
  const links = use(SessionPanelLinksContext);
  const { descriptor, scope, attachment } = props;
  const view = usePanelHostView({
    ...props,
    blocks: SUPPORTED_PANEL_BLOCKS,
    renderBlocks: renderPanelBlocks,
    onOpenSession: links.onOpenSession,
  });
  const { connection, tree } = view;
  const { phase, snapshot } = connection.state;
  const frame = { title: descriptor.title, icon: descriptor.icon, onClose };

  if (!tree || phase === "opening" || BLOCKED_PHASES.has(phase)) {
    return <PanelWithoutTree descriptor={descriptor} frame={frame} view={view} />;
  }

  const crashed = phase === "crashed";
  const content = (
    <OpenPanel
      crash={
        crashed ? (
          <PanelCrashBand extensionName={descriptor.extension} onRetry={connection.retry} />
        ) : undefined
      }
      frame={{
        ...frame,
        className: crashed ? CRASHED_TABS_CLASS : undefined,
        titleAccessory: phase === "reconnecting" ? <PanelReconnectingCue /> : undefined,
      }}
      tree={tree}
      view={view}
    >
      <PanelHostBody
        citationKey={view.citationKey}
        currentTab={view.currentTab}
        revision={snapshot?.revision}
        tree={tree}
      />
    </OpenPanel>
  );
  return (
    <PanelBlockHostContext value={view.host}>
      {view.isSwarm ? (
        <SwarmInspection attachment={attachment} scope={scope} tree={tree} view={view}>
          {content}
        </SwarmInspection>
      ) : (
        content
      )}
      <PanelActionConfirm actions={view.actions} />
    </PanelBlockHostContext>
  );
}
