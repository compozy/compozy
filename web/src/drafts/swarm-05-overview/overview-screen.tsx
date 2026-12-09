/**
 * Swarm Overview screen (S6 full header + S7 Overview tab).
 * Composes `SwarmWindow`, `SwarmPanel` (`density="full"`), flat `AttentionQueue`,
 * cross-highlighted `ActivityPulse`, flat `GroupProgressList` ("Assignments"), and `WaitingChain`.
 */
import { toast } from "@compozy/ui";

import { ActivityPulse } from "../swarm-shared/activity-pulse";
import { AttentionQueue } from "../swarm-shared/attention-queue";
import { selectWaitingChains } from "../swarm-shared/fixtures/selectors";
import { goToDraft } from "../swarm-shared/go-to-state";
import { useOverviewState } from "../swarm-shared/hooks/use-overview-state";
import type { SwarmSnapshot } from "../swarm-shared/model";
import { SwarmPanel } from "../swarm-shared/swarm-panel";
import { SwarmWindow } from "../swarm-shared/swarm-window";
import { WaitingChain } from "../swarm-shared/waiting-chain";
import { GroupProgressList } from "./group-progress-list";

export interface OverviewPreset {
  swarm: SwarmSnapshot;
  defaultFoldedGroups?: boolean;
  hideFinishedByDefault?: boolean;
  startAttentionOpen?: boolean;
}

export function OverviewScreen({ preset }: { preset: OverviewPreset }) {
  const {
    liveSwarm,
    queue,
    panelOpen,
    setPanelOpen,
    selectedBucket,
    setSelectedBucket,
    highlightedAttentionId,
    setHighlightedAttentionId,
    togglePause,
  } = useOverviewState(preset.swarm, preset.startAttentionOpen ?? true);

  const waitingRows = selectWaitingChains(liveSwarm.members);

  const panel = (
    <SwarmPanel
      headerProps={{
        onPauseToggle: togglePause,
        onSelectBucket: setSelectedBucket,
        selectedBucket,
      }}
      onClose={() => setPanelOpen(false)}
      swarm={liveSwarm}
      tab="overview"
    >
      <div className="flex flex-col gap-4 px-4 py-3">
        {liveSwarm.state !== "finished" ? (
          <AttentionQueue
            announcement={queue.announcement}
            drafts={queue.drafts}
            highlightedId={highlightedAttentionId}
            items={queue.items}
            onAction={item => toast(`${item.title} handled.`)}
            onAnswer={queue.answerItem}
            onDraftChange={queue.setDraft}
            onHoverItem={setHighlightedAttentionId}
            onRetry={queue.retryItem}
            onSelectOpen={queue.setOpenId}
            openId={queue.openId}
          />
        ) : null}

        {liveSwarm.pulseEvents.length > 0 ? (
          <ActivityPulse
            events={liveSwarm.pulseEvents}
            highlightedAttentionId={highlightedAttentionId}
            onHoverAttention={setHighlightedAttentionId}
            onSelectEvent={event => {
              if (event.attentionId) queue.setOpenId(event.attentionId);
              else if (event.messageSeq) goToDraft("swarm-07-messages", "citation-jump");
            }}
          />
        ) : null}

        {waitingRows.length > 0 ? (
          <WaitingChain
            onSelectMember={() => goToDraft("swarm-08-members")}
            rows={waitingRows}
          />
        ) : null}

        <GroupProgressList
          assignments={liveSwarm.assignments}
          defaultFolded={Boolean(preset.defaultFoldedGroups)}
          groups={liveSwarm.groups}
          hideFinishedByDefault={Boolean(preset.hideFinishedByDefault)}
          members={liveSwarm.members}
          onClearFilter={() => setSelectedBucket(null)}
          selectedBucket={selectedBucket}
        />
      </div>
    </SwarmPanel>
  );

  return (
    <SwarmWindow
      onPanelOpenChange={setPanelOpen}
      panel={panel}
      panelOpen={panelOpen}
      swarm={liveSwarm}
    />
  );
}
