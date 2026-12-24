import { cn } from "@compozy/ui";
import { useStore } from "@xstate/store-react";
import { use, type ReactNode } from "react";

import type { StreamEventSource } from "@/lib/ticketed-event-source";

import type { PanelScope } from "../adapters/session-panels-api";
import type { PanelAttachmentSource } from "../hooks/use-panel-connection";
import { usePanelHostView, type PanelHostView } from "../hooks/use-panel-host-view";
import { hasRosterList } from "../lib/panel-member-roster";
import { hasPanelVisualizations, panelTabItem } from "../lib/panel-tree";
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
import { PanelDraftPlaceContext, PanelDraftsContext } from "../contexts/panel-drafts-context";
import { draftPlace, panelDraftsLogic } from "../stores/panel-drafts-store";
import { MemberRoster } from "./blocks/member-roster";
import { SUPPORTED_PANEL_BLOCKS } from "./blocks/panel-block-registry";
import { PanelBlockList, PanelBlockView } from "./blocks/panel-block-view";
import { PanelBlockBoundary } from "./blocks/panel-block-states";
import { PanelActionConfirm } from "./panel-action-confirm";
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

function renderPanelBlocks(blocks: readonly PanelBlock[] | undefined) {
  return <PanelBlockList blocks={blocks} />;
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
 * (ADR-001 decision 5, ADR-006). The host separately gates run-scoped events on the Swarm
 * panel ID. Stories can render this body from a fixture tree.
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
  // A tab of rich visualizations reads as a story: a larger sentence, wider padding, 28 px
  // sections and no dividers (`_uiux.md` density calibration). The blocks decide, never the name.
  const story = hasPanelVisualizations(currentTab?.blocks);
  const headerId = tree.header?.id;
  return (
    <div
      className={cn(
        "flex min-w-0 flex-1 flex-col",
        story
          ? "@container/panel-body gap-7 px-4 py-5 @min-[26rem]/panel-body:px-6 [&>[data-slot=panel-text-block]:first-child_span]:text-body"
          : "gap-3 px-4 py-3"
      )}
      data-density={story ? "story" : undefined}
      data-revision={revision}
    >
      {currentTab ? (
        <PanelDraftPlaceContext value={draftPlace(headerId, currentTab.id)}>
          <CurrentTabBlocks tab={currentTab} headerId={headerId} citationKey={citationKey} />
        </PanelDraftPlaceContext>
      ) : null}
      <PanelDraftPlaceContext value={draftPlace(headerId)}>
        <PanelBlockList blocks={tree.blocks} />
      </PanelDraftPlaceContext>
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
      tabs={view.tabs.map(panelTabItem)}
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
 * One open extension panel (US-029, US-032, US-033): the view session, the host states, the
 * block tree through the registry, and the host-drawn action confirmation.
 */
export function SessionPanelHost({ onClose, ...props }: SessionPanelHostProps) {
  const links = use(SessionPanelLinksContext);
  // Above each state of the connection and each swarm, so an unsent text outlives both.
  const drafts = useStore(panelDraftsLogic);
  const { descriptor, scope } = props;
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
    <PanelDraftsContext value={drafts}>
      <PanelBlockHostContext value={view.host}>
        {view.isSwarm ? (
          <SwarmPanelScope scope={scope} swarmId={tree.header?.id}>
            {content}
          </SwarmPanelScope>
        ) : (
          content
        )}
        <PanelActionConfirm actions={view.actions} />
      </PanelBlockHostContext>
    </PanelDraftsContext>
  );
}
