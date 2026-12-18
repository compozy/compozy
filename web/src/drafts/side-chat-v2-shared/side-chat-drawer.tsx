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
import type { SideChatWorkspace } from "./use-side-chat-workspace";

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
  const {
    openSides,
    closedSides,
    draftTabs,
    selection,
    seenRevisions,
    sideDraftText,
    setSideDraftText,
    sideDraftAttachments,
    setSideDraftAttachments,
    agentSwitchTarget,
    setAgentSwitchTarget,
    agentSwitchRefusal,
    setAgentSwitchRefusal,
    renamingSideId,
    setRenamingSideId,
    deleteDialogSideId,
    setDeleteDialogSideId,
    deleteConflict,
    closeConfirmSideId,
    setCloseConfirmSideId,
    closedPopoverOpen,
    setClosedPopoverOpen,
    mcpPopoverOpen,
    setMcpPopoverOpen,
    subagentDrillIn,
    setSubagentDrillIn,
    promotedBanner,
    setPromotedBanner,
    mainStatusKind,
    mainReadOnly,
  } = workspace;

  const activeSide =
    selection?.kind === "side" ? (openSides.find(item => item.id === selection.id) ?? null) : null;
  const activeDraft =
    selection?.kind === "draft"
      ? (draftTabs.find(item => item.id === selection.draftId) ?? null)
      : null;

  const drillSide = subagentDrillIn
    ? (openSides.find(item => item.id === subagentDrillIn.sideId) ?? null)
    : null;
  const drillRecord =
    drillSide && subagentDrillIn
      ? (drillSide.subagents.find(item => item.view.id === subagentDrillIn.subagentId) ?? null)
      : null;

  const deleteTargetSide = deleteDialogSideId
    ? (openSides.find(item => item.id === deleteDialogSideId) ??
      closedSides.find(item => item.id === deleteDialogSideId) ??
      null)
    : null;
  const closeConfirmSide = closeConfirmSideId
    ? (openSides.find(item => item.id === closeConfirmSideId) ?? null)
    : null;

  return (
    <aside
      aria-label="Side chats"
      className="flex h-full shrink-0 flex-col overflow-hidden border-l border-line bg-canvas"
      data-side-chat-pane="true"
      data-testid="side-chat-v2-drawer"
      style={{ width: `${widthPx}px` }}
    >
      <SideTabStrip
        closedPopoverOpen={closedPopoverOpen}
        closedSides={closedSides}
        draftTabs={draftTabs}
        mainStatusKind={mainStatusKind}
        onCancelRename={() => setRenamingSideId(null)}
        onCloseSide={workspace.requestCloseSide}
        onClosedPopoverOpenChange={setClosedPopoverOpen}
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
        onStartRename={setRenamingSideId}
        onStopSide={workspace.stopSide}
        openSides={openSides}
        renamingSideId={renamingSideId}
        seenRevisions={seenRevisions}
        selection={selection}
        viewer={viewer}
      />

      {promotedBanner ? (
        <div
          className="flex shrink-0 items-center justify-between gap-2 border-b border-line-soft bg-canvas-soft px-3.5 py-2 text-small-body"
          data-testid="side-chat-promoted-toast-banner"
          role="status"
        >
          <span className="min-w-0 truncate text-fg">
            <span className="font-medium text-fg-strong">Promoted to session</span>
            <span className="text-muted-foreground"> · {promotedBanner.title}</span>
          </span>
          <Button
            onClick={() => {
              toast(`Opening top-level session "${promotedBanner.title}"`);
              setPromotedBanner(null);
            }}
            size="xs"
            type="button"
            variant="secondary"
          >
            Open session
            <ArrowUpRight aria-hidden="true" data-icon="inline-end" />
          </Button>
        </div>
      ) : null}

      {drillSide && drillRecord ? (
        <SideSubagentDrillIn
          onAnswerClarification={optionId =>
            workspace.answerSubagentClarification(drillSide.id, drillRecord.view.id, optionId)
          }
          onBack={() => setSubagentDrillIn(null)}
          onDecidePermission={decision =>
            workspace.resolveSubagentPermission(drillSide.id, drillRecord.view.id, decision)
          }
          onStop={() => workspace.stopSide(drillSide.id)}
          record={drillRecord}
          sideTitle={drillSide.name}
          viewer={viewer}
        />
      ) : activeDraft ? (
        <>
          <SideDraftBody
            draft={activeDraft}
            onRetry={() => workspace.submitDraft(activeDraft.id)}
            viewer={viewer}
          />
          <SideChatComposer
            agentName={activeDraft.agentName}
            attachments={activeDraft.attachments}
            disabled={viewer}
            mcpData={SIDE_MCP_DATA_HEALTHY}
            mcpSummary={SIDE_MCP_SUMMARY_HEALTHY}
            mode="draft"
            onAddSampleAttachment={() => workspace.addSampleAttachmentToDraft(activeDraft.id)}
            onAgentChange={nextAgent => {
              workspace.updateDraft(activeDraft.id, item => ({
                ...item,
                agentName: nextAgent,
                runtime: defaultRuntimeForAgent(nextAgent),
              }));
            }}
            onRemoveAttachment={localId => {
              workspace.updateDraft(activeDraft.id, item => ({
                ...item,
                attachments: item.attachments.filter(att => att.localId !== localId),
              }));
            }}
            onRuntimeChange={(next, nextSpeed) => {
              workspace.updateDraft(activeDraft.id, item => ({
                ...item,
                runtime: next,
                speed: nextSpeed ?? item.speed,
              }));
            }}
            onSend={() => workspace.submitDraft(activeDraft.id)}
            onSpeedChange={nextSpeed => {
              workspace.updateDraft(activeDraft.id, item => ({ ...item, speed: nextSpeed }));
            }}
            onTextChange={nextText => {
              workspace.updateDraft(activeDraft.id, item => ({ ...item, text: nextText }));
            }}
            runtime={activeDraft.runtime}
            speed={activeDraft.speed}
            text={activeDraft.text}
          />
        </>
      ) : activeSide ? (
        <>
          <ActiveSideTranscript
            mainReadOnly={mainReadOnly}
            onOpenSubagent={subId =>
              setSubagentDrillIn({ sideId: activeSide.id, subagentId: subId })
            }
            onSendToMain={workspace.sendSideAnswerToMain}
            side={activeSide}
            viewer={viewer}
          />
          <SideChatComposer
            agentName={activeSide.agent_name}
            agentSwitchRefusal={agentSwitchRefusal[activeSide.id] ?? null}
            attachments={sideDraftAttachments[activeSide.id] ?? []}
            disabled={viewer}
            mcpData={activeSide.mcp_data}
            mcpOpen={mcpPopoverOpen}
            mcpSummary={activeSide.mcp_summary}
            mode="active"
            onAddSampleAttachment={() => workspace.addSampleAttachmentToSide(activeSide.id)}
            onAgentChange={nextAgent => {
              setAgentSwitchRefusal(prev => ({ ...prev, [activeSide.id]: null }));
              if (nextAgent === activeSide.agent_name) {
                setAgentSwitchTarget(prev => ({ ...prev, [activeSide.id]: null }));
                return;
              }
              setAgentSwitchTarget(prev => ({ ...prev, [activeSide.id]: nextAgent }));
            }}
            onCancelAgentSwitch={() => {
              setAgentSwitchTarget(prev => ({ ...prev, [activeSide.id]: null }));
              setAgentSwitchRefusal(prev => ({ ...prev, [activeSide.id]: null }));
            }}
            onMcpCheckServer={serverName => workspace.checkMcpServer(activeSide.id, serverName)}
            onMcpOpenChange={setMcpPopoverOpen}
            onOpenSubagent={subagent =>
              setSubagentDrillIn({ sideId: activeSide.id, subagentId: subagent.id })
            }
            onRemoveAttachment={localId => {
              setSideDraftAttachments(prev => ({
                ...prev,
                [activeSide.id]: (prev[activeSide.id] ?? []).filter(att => att.localId !== localId),
              }));
            }}
            onRemoveQueuedPrompt={promptId => {
              toast(`Removed queued prompt (${promptId})`);
            }}
            onRuntimeChange={(next, nextSpeed) =>
              workspace.updateSideRuntime(activeSide.id, next, nextSpeed)
            }
            onSend={() => workspace.sendActiveSideMessage(activeSide.id)}
            onSpeedChange={nextSpeed =>
              workspace.updateSideRuntime(activeSide.id, activeSide.runtime, nextSpeed)
            }
            onStop={() => workspace.stopSide(activeSide.id)}
            onStopSubagent={() => workspace.stopSide(activeSide.id)}
            onTextChange={nextText =>
              setSideDraftText(prev => ({ ...prev, [activeSide.id]: nextText }))
            }
            pendingSwitchAgent={agentSwitchTarget[activeSide.id] ?? null}
            prompting={activeSide.prompting}
            queuedPrompts={activeSide.queued_prompts}
            runtime={activeSide.runtime}
            speed={activeSide.speed}
            subagents={activeSide.subagents.map(rec => rec.view)}
            text={sideDraftText[activeSide.id] ?? ""}
          />
        </>
      ) : (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
          <p className="text-body font-medium text-fg-strong">No open side chats</p>
          <Button
            onClick={() => workspace.openNewDraft()}
            size="sm"
            type="button"
            variant="secondary"
          >
            New side chat
          </Button>
        </div>
      )}

      <SideChatLifecycleDialogs
        closeConfirmSide={closeConfirmSide}
        deleteConflict={deleteConflict}
        deleteSide={deleteTargetSide}
        deleteUnsentDraft={deleteTargetSide ? (sideDraftText[deleteTargetSide.id] ?? "") : ""}
        onCloseConfirmOpenChange={open => {
          if (!open) setCloseConfirmSideId(null);
        }}
        onConfirmClose={workspace.archiveSideImmediate}
        onConfirmDelete={workspace.confirmDeleteSide}
        onDeleteOpenChange={open => {
          if (!open) setDeleteDialogSideId(null);
        }}
        onSimulateNotSide={workspace.simulateNotSideConflict}
      />
    </aside>
  );
}
