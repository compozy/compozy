import { ArrowUpRight } from "@compozy/ui/icons";

import { Button, toast } from "@compozy/ui";

import {
  SIDE_MCP_DATA_HEALTHY,
  SIDE_MCP_SUMMARY_HEALTHY,
  defaultRuntimeForAgent,
} from "./fixtures";
import { ActiveSideTranscript, SideDraftBody } from "./side-active-transcript";
import { SideChatComposer } from "./side-composer";
import { SideChatLifecycleDialogs } from "./side-lifecycle-dialogs";
import { SideSubagentDrillIn } from "./side-subagent-drill-in";
import { SideTabStrip } from "./side-tab-strip";
import type { SideChatStagedAttachment, SideChatV2Item, SideDraftTab } from "./types";
import type { SideChatWorkspace } from "./hooks/use-side-chat-workspace";

const EMPTY_ATTACHMENTS: readonly SideChatStagedAttachment[] = [];

function PromotedBannerBar({ title, onDismiss }: { title: string; onDismiss: () => void }) {
  return (
    <div
      className="flex shrink-0 items-center justify-between gap-3 bg-surface-2 px-4 py-2.5 text-small-body"
      data-testid="side-chat-promoted-toast-banner"
      role="status"
    >
      <span className="min-w-0 truncate text-fg">
        <span className="font-medium text-fg-strong">Promoted to session</span>
        <span className="text-muted-foreground"> · {title}</span>
      </span>
      <Button
        onClick={() => {
          toast.message(`Opening session "${title}"`);
          onDismiss();
        }}
        size="xs"
        type="button"
        variant="secondary"
      >
        Open session
        <ArrowUpRight aria-hidden="true" data-icon="inline-end" />
      </Button>
    </div>
  );
}

function SideDrawerDraftPane({
  draft,
  viewer,
  workspace,
}: {
  draft: SideDraftTab;
  viewer: boolean;
  workspace: SideChatWorkspace;
}) {
  return (
    <>
      <SideDraftBody
        draft={draft}
        onRetry={() => workspace.submitDraft(draft.id)}
        viewer={viewer}
      />
      <SideChatComposer
        agentName={draft.agentName}
        attachments={draft.attachments}
        disabled={viewer}
        mcpData={SIDE_MCP_DATA_HEALTHY}
        mcpSummary={SIDE_MCP_SUMMARY_HEALTHY}
        mode="draft"
        onAddSampleAttachment={() => workspace.addSampleAttachmentToDraft(draft.id)}
        onAgentChange={nextAgent => {
          workspace.updateDraft(draft.id, item => ({
            ...item,
            agentName: nextAgent,
            runtime: defaultRuntimeForAgent(nextAgent),
          }));
        }}
        onRemoveAttachment={localId => {
          workspace.updateDraft(draft.id, item => ({
            ...item,
            attachments: item.attachments.filter(att => att.localId !== localId),
          }));
        }}
        onRuntimeChange={(next, nextSpeed) => {
          workspace.updateDraft(draft.id, item => ({
            ...item,
            runtime: next,
            speed: nextSpeed ?? item.speed,
          }));
        }}
        onSend={() => workspace.submitDraft(draft.id)}
        onSpeedChange={nextSpeed => {
          workspace.updateDraft(draft.id, item => ({ ...item, speed: nextSpeed }));
        }}
        onTextChange={nextText => {
          workspace.updateDraft(draft.id, item => ({ ...item, text: nextText }));
        }}
        runtime={draft.runtime}
        speed={draft.speed}
        text={draft.text}
      />
    </>
  );
}

function SideDrawerActivePane({
  side,
  viewer,
  workspace,
}: {
  side: SideChatV2Item;
  viewer: boolean;
  workspace: SideChatWorkspace;
}) {
  return (
    <>
      <ActiveSideTranscript
        mainReadOnly={workspace.mainReadOnly}
        onOpenSubagent={subId =>
          workspace.setSubagentDrillIn({ sideId: side.id, subagentId: subId })
        }
        onSendToMain={workspace.sendSideAnswerToMain}
        side={side}
        viewer={viewer}
      />
      <SideChatComposer
        agentName={side.agent_name}
        agentSwitchRefusal={workspace.agentSwitchRefusal[side.id] ?? null}
        attachments={workspace.sideDraftAttachments[side.id] ?? EMPTY_ATTACHMENTS}
        disabled={viewer}
        mcpData={side.mcp_data}
        mcpOpen={workspace.mcpPopoverOpen}
        mcpSummary={side.mcp_summary}
        mode="active"
        onAddSampleAttachment={() => workspace.addSampleAttachmentToSide(side.id)}
        onAgentChange={nextAgent => {
          workspace.setAgentSwitchRefusal(prev => ({ ...prev, [side.id]: null }));
          const nextTarget = nextAgent === side.agent_name ? null : nextAgent;
          workspace.setAgentSwitchTarget(prev => ({ ...prev, [side.id]: nextTarget }));
        }}
        onCancelAgentSwitch={() => {
          workspace.setAgentSwitchTarget(prev => ({ ...prev, [side.id]: null }));
          workspace.setAgentSwitchRefusal(prev => ({ ...prev, [side.id]: null }));
        }}
        onMcpCheckServer={serverName => workspace.checkMcpServer(side.id, serverName)}
        onMcpOpenChange={workspace.setMcpPopoverOpen}
        onOpenSubagent={subagent =>
          workspace.setSubagentDrillIn({ sideId: side.id, subagentId: subagent.id })
        }
        onRemoveAttachment={localId => {
          workspace.setSideDraftAttachments(prev => ({
            ...prev,
            [side.id]: (prev[side.id] ?? []).filter(att => att.localId !== localId),
          }));
        }}
        onRemoveQueuedPrompt={id => workspace.removeQueuedPrompt(side.id, id)}
        onRuntimeChange={(next, nextSpeed) => workspace.updateSideRuntime(side.id, next, nextSpeed)}
        onSend={() => workspace.sendActiveSideMessage(side.id)}
        onSpeedChange={nextSpeed => workspace.updateSideRuntime(side.id, side.runtime, nextSpeed)}
        onStop={() => workspace.stopSide(side.id)}
        onStopSubagent={subagent => workspace.stopSubagent(side.id, subagent.id)}
        onTextChange={nextText =>
          workspace.setSideDraftText(prev => ({ ...prev, [side.id]: nextText }))
        }
        pendingSwitchAgent={workspace.agentSwitchTarget[side.id] ?? null}
        prompting={side.prompting}
        queuedPrompts={side.queued_prompts}
        runtime={side.runtime}
        speed={side.speed}
        subagents={side.subagents.map(rec => rec.view)}
        text={workspace.sideDraftText[side.id] ?? ""}
      />
    </>
  );
}

function SideDrawerBody({ viewer, workspace }: { viewer: boolean; workspace: SideChatWorkspace }) {
  const { selection } = workspace;

  if (selection?.kind === "draft") {
    const { draftId } = selection;
    const activeDraft = workspace.draftTabs.find(item => item.id === draftId);
    if (activeDraft) {
      return <SideDrawerDraftPane draft={activeDraft} viewer={viewer} workspace={workspace} />;
    }
  }

  if (selection?.kind === "side") {
    const { id: sideId } = selection;
    const activeSide = workspace.openSides.find(item => item.id === sideId);
    if (activeSide) {
      return <SideDrawerActivePane side={activeSide} viewer={viewer} workspace={workspace} />;
    }
  }

  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
      <p className="text-body font-medium text-fg-strong">No open side chats</p>
      <Button onClick={() => workspace.openNewDraft()} size="sm" type="button" variant="secondary">
        New side chat
      </Button>
    </div>
  );
}

export interface SideChatDrawerProps {
  workspace: SideChatWorkspace;
  widthPx: number;
  viewer?: boolean;
  onMainStatusActivate?: () => void;
}

/**
 * The docked Side Chat v2 drawer (`data-side-chat-pane`).
 * Hosts the S1 tab strip, S2 draft composer, S3 active side transcript & composer,
 * S4 lifecycle dialogs, and S5 inline subagent drill-in.
 */
export function SideChatDrawer({
  workspace,
  widthPx,
  viewer = false,
  onMainStatusActivate,
}: SideChatDrawerProps) {
  const { subagentDrillIn, openSides, closedSides, deleteDialogSideId, closeConfirmSideId } =
    workspace;
  const drillSide = openSides.find(item => item.id === subagentDrillIn?.sideId);
  const drillRecord = drillSide?.subagents.find(
    item => item.view.id === subagentDrillIn?.subagentId
  );
  const deleteTargetSide =
    openSides.find(item => item.id === deleteDialogSideId) ??
    closedSides.find(item => item.id === deleteDialogSideId) ??
    null;
  const closeConfirmSide = openSides.find(item => item.id === closeConfirmSideId) ?? null;

  return (
    <aside
      aria-label="Side chats"
      className="flex h-full min-w-0 max-w-full shrink-0 flex-col overflow-hidden border-l border-line bg-canvas"
      data-side-chat-pane="true"
      data-testid="side-chat-v2-drawer"
      style={{ width: `${widthPx}px` }}
    >
      {drillSide && drillRecord ? (
        <SideSubagentDrillIn
          onAnswerClarification={optionId =>
            workspace.answerSubagentClarification(drillSide.id, drillRecord.view.id, optionId)
          }
          mainStatusKind={workspace.mainStatusKind}
          onMainStatusActivate={onMainStatusActivate}
          onHide={() => workspace.setPanelOpen(false)}
          onBack={() => workspace.setSubagentDrillIn(null)}
          onDecidePermission={decision =>
            workspace.resolveSubagentPermission(drillSide.id, drillRecord.view.id, decision)
          }
          onStop={() => workspace.stopSubagent(drillSide.id, drillRecord.view.id)}
          record={drillRecord}
          sideTitle={drillSide.name}
          viewer={viewer}
        />
      ) : (
        <>
          <SideTabStrip
            closedPopoverOpen={workspace.closedPopoverOpen}
            closedSides={workspace.closedSides}
            draftTabs={workspace.draftTabs}
            mainStatusKind={workspace.mainStatusKind}
            onCancelRename={() => workspace.setRenamingSideId(null)}
            onCloseSide={workspace.requestCloseSide}
            onClosedPopoverOpenChange={workspace.setClosedPopoverOpen}
            onCommitRename={workspace.renameSide}
            onDeleteSide={workspace.requestDeleteSide}
            onDiscardDraft={workspace.discardDraft}
            onHide={() => workspace.setPanelOpen(false)}
            onMainStatusActivate={onMainStatusActivate}
            onNewDraft={() => workspace.openNewDraft()}
            onPromoteSide={workspace.promoteSide}
            onReopenClosedSide={workspace.reopenClosedSide}
            onSelectDraft={workspace.selectDraft}
            onSelectSide={workspace.selectSide}
            onStartRename={workspace.setRenamingSideId}
            onStopSide={workspace.stopSide}
            openSides={workspace.openSides}
            renamingSideId={workspace.renamingSideId}
            seenRevisions={workspace.seenRevisions}
            selection={workspace.selection}
            viewer={viewer}
          />

          {workspace.promotedBanner ? (
            <PromotedBannerBar
              onDismiss={() => workspace.setPromotedBanner(null)}
              title={workspace.promotedBanner.title}
            />
          ) : null}

          <SideDrawerBody viewer={viewer} workspace={workspace} />
        </>
      )}

      <SideChatLifecycleDialogs
        closeConfirmSide={closeConfirmSide}
        deleteConflict={workspace.deleteConflict}
        deleteSide={deleteTargetSide}
        hasUnsentDraft={Boolean(
          deleteTargetSide &&
          (workspace.sideDraftText[deleteTargetSide.id]?.trim() ||
            workspace.sideDraftAttachments[deleteTargetSide.id]?.length)
        )}
        onCloseConfirmOpenChange={open => {
          if (!open) workspace.setCloseConfirmSideId(null);
        }}
        onConfirmClose={workspace.archiveSideImmediate}
        onConfirmDelete={workspace.confirmDeleteSide}
        onDeleteOpenChange={open => {
          if (!open) workspace.setDeleteDialogSideId(null);
        }}
      />
    </aside>
  );
}
