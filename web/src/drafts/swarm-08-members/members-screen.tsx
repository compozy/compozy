/**
 * Swarm · Members screen (`swarm-08-members`, S9 + S12 member dialogs).
 * Renders inside the real CompozyOS shell (`SwarmWindow`) and `SwarmPanel` (`tab="members"`).
 * Supports grouped list view (40 px rows), two-band 86-member grid view, condensed member detail
 * with step well and Markdown messages, per-state actions menu, Change model dialog, and confirms.
 */
import { toast } from "@compozy/ui";

import { useOpenOnMount } from "../sessions-by-computer-kit/hooks/use-open-on-mount";
import { selectHelpersOf } from "../swarm-shared/fixtures/selectors";
import { goToDraft } from "../swarm-shared/go-to-state";
import type { SwarmMember, SwarmSnapshot } from "../swarm-shared/model";
import { SwarmPanel } from "../swarm-shared/swarm-panel";
import type { SwarmRailPreset } from "../swarm-shared/swarm-rail";
import { SwarmWindow } from "../swarm-shared/swarm-window";
import {
  useMembersState,
  type MemberDialogState,
  type MembersFailureToast,
  type MembersViewMode,
} from "../swarm-shared/members/hooks/use-members-state";
import type { MemberActionHandlers } from "../swarm-shared/members/member-actions-menu";
import {
  ChangeModelDialog,
  RetireMemberDialog,
  StopTurnDialog,
} from "../swarm-shared/members/member-dialogs";
import { MemberDetailView } from "../swarm-shared/members/member-detail-view";
import { MemberGridView } from "../swarm-shared/members/member-grid-view";
import { messagesForMember } from "../swarm-shared/members/member-presets";
import { MembersListView } from "./members-list-view";
import { MembersToolbar } from "./members-toolbar";

export interface MembersPreset {
  swarm: SwarmSnapshot;
  initialViewMode?: MembersViewMode;
  initialFoldedParents?: readonly string[];
  initialPreviousOpen?: boolean;
  scrollToPreviousOnMount?: boolean;
  initialDetailMemberName?: string | null;
  initialDialog?: MemberDialogState;
  initialRetireFailure?: MembersFailureToast | null;
  openOnMountSelector?: string;
  railPreset?: SwarmRailPreset;
  useVolumeMessages?: boolean;
}

export function MembersScreen({ preset }: { preset: MembersPreset }) {
  useOpenOnMount(preset.openOnMountSelector);

  const state = useMembersState({
    swarm: preset.swarm,
    initialViewMode: preset.initialViewMode,
    initialFoldedParents: preset.initialFoldedParents,
    initialPreviousOpen: preset.initialPreviousOpen,
    scrollToPreviousOnMount: preset.scrollToPreviousOnMount,
    initialDetailMemberName: preset.initialDetailMemberName,
    initialDialog: preset.initialDialog,
    initialRetireFailure: preset.initialRetireFailure,
  });

  const actionHandlers: MemberActionHandlers = {
    onOpenConversation: (member: SwarmMember) =>
      toast.message(`Opened session conversation for ${member.name}.`),
    onMessage: (member: SwarmMember) => {
      toast.message(`Messaging @${member.name} in Messages.`);
      goToDraft("swarm-07-messages", "compose-mention");
    },
    onStopTurn: (member: SwarmMember) =>
      state.openDialog({ kind: "stop-turn", memberName: member.name }),
    onChangeModel: (member: SwarmMember) =>
      state.openDialog({ kind: "change-model", memberName: member.name }),
    onRetire: (member: SwarmMember) =>
      state.openDialog({ kind: "retire", memberName: member.name }),
  };

  const dialogLiveHelpers =
    state.dialog?.kind === "retire" && state.dialogMember
      ? selectHelpersOf(state.swarm.members, state.dialogMember.name).filter(h => !h.retired)
      : [];

  /** Keep lead age strictly equal to the swarm's own age. */
  const syncedLead: SwarmMember = {
    ...state.swarm.lead,
    startedAt: state.swarm.startedAt,
    elapsedLabel: state.swarm.elapsedLabel,
  };
  const headerBucket = state.bucketFilter === "retired" ? null : state.bucketFilter;

  const panel = (
    <SwarmPanel
      headerProps={{
        onPauseToggle: state.togglePause,
        onSelectBucket: state.setBucketFilter,
        onSelectMember: member => state.openDetail(member),
        selectedBucket: headerBucket,
      }}
      onClose={() => state.setPanelOpen(false)}
      scrollBody={false}
      swarm={state.swarm}
      tab="members"
    >
      {state.detailMember ? (
        <div
          className="min-h-0 flex-1 overflow-x-hidden overflow-y-auto"
          data-testid="members-scroll-viewport"
        >
          <MemberDetailView
            actions={actionHandlers}
            helpers={selectHelpersOf(state.swarm.members, state.detailMember.name)}
            member={state.detailMember}
            onBack={state.closeDetail}
            onOpenBrief={() => goToDraft("swarm-07-messages", "citation-jump")}
            onSelectHelper={helper => state.openDetail(helper)}
            onViewMessages={() => goToDraft("swarm-07-messages", "filter-member")}
            recentMessages={messagesForMember(
              state.detailMember.name,
              Boolean(preset.useVolumeMessages)
            )}
            swarmTotalTokens={state.swarm.usage.totalTokens}
          />
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          <MembersToolbar
            bucketFilter={state.bucketFilter}
            members={state.swarm.members}
            onSelectBucket={state.setBucketFilter}
            onViewModeChange={state.setViewMode}
            viewMode={state.viewMode}
          />
          <div
            className="min-h-0 flex-1 overflow-x-hidden overflow-y-auto"
            data-testid="members-scroll-viewport"
          >
            {state.viewMode === "grid" ? (
              <MemberGridView
                filter={state.bucketFilter}
                members={state.swarm.members}
                onInspectMember={state.openDetail}
              />
            ) : (
              <MembersListView
                actions={actionHandlers}
                bucketFilter={headerBucket}
                foldedParents={state.foldedParents}
                lead={syncedLead}
                members={state.swarm.members}
                onClearFilter={() => state.setBucketFilter(null)}
                onSelectMember={state.openDetail}
                onToggleParentFold={state.toggleParentFold}
                onTogglePreviousOpen={() => state.setPreviousOpen(prev => !prev)}
                previousOpen={state.previousOpen}
                previousSectionRef={state.previousSectionRef}
              />
            )}
          </div>
        </div>
      )}
    </SwarmPanel>
  );

  const dialogs = (
    <>
      <ChangeModelDialog
        initialSelection={
          state.dialog?.kind === "change-model" ? state.dialog.initialSelection : undefined
        }
        member={state.dialog?.kind === "change-model" ? state.dialogMember : null}
        onOpenChange={open => {
          if (!open) state.closeDialog();
        }}
        onSave={state.confirmChangeModel}
      />
      <StopTurnDialog
        member={state.dialog?.kind === "stop-turn" ? state.dialogMember : null}
        onConfirm={state.confirmStopTurn}
        onOpenChange={open => {
          if (!open) state.closeDialog();
        }}
      />
      <RetireMemberDialog
        liveHelpers={dialogLiveHelpers}
        member={state.dialog?.kind === "retire" ? state.dialogMember : null}
        onConfirm={state.confirmRetire}
        onOpenChange={open => {
          if (!open) state.closeDialog();
        }}
      />
    </>
  );

  return (
    <SwarmWindow
      onPanelOpenChange={state.setPanelOpen}
      overlay={dialogs}
      panel={panel}
      panelOpen={state.panelOpen}
      railPreset={preset.railPreset ?? "folded"}
      swarm={state.swarm}
    />
  );
}
