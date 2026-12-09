/**
 * Swarm · Controls screen (`swarm-06-controls`, S6 header states + S12 swarm dialogs).
 * Renders inside the real CompozyOS shell (`SwarmWindow`) and `SwarmPanel` (`tab="overview"`,
 * `headerDensity="full"`). Reuses Overview body components directly by import (no copied body)
 * and wires every header control (Pause/Resume, earlier-swarm selector, Stop, Finish, Limits).
 */
import { ArrowLeft, MessageSquare, SlidersHorizontal } from "@compozy/ui/icons";

import {
  Button,
  Pill,
  Time,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  toast,
} from "@compozy/ui";

import { useOpenOnMount } from "../sessions-by-computer-kit/hooks/use-open-on-mount";
import { GroupProgressList } from "../swarm-05-overview/group-progress-list";
import { ActivityPulse } from "../swarm-shared/activity-pulse";
import { AttentionQueue } from "../swarm-shared/attention-queue";
import { selectWaitingChains } from "../swarm-shared/fixtures/selectors";
import { goToDraft } from "../swarm-shared/go-to-state";
import type { EarlierSwarmRef, SwarmAttentionItem, SwarmSnapshot } from "../swarm-shared/model";
import { SwarmPanel } from "../swarm-shared/swarm-panel";
import type { SwarmRailPreset } from "../swarm-shared/swarm-rail";
import { SwarmWindow } from "../swarm-shared/swarm-window";
import { WaitingChain } from "../swarm-shared/waiting-chain";
import {
  useControlsState,
  type ControlsDialogKind,
  type LimitsFormDraft,
  type LimitsFormErrors,
} from "../swarm-shared/members/hooks/use-controls-state";
import { formatShortMonthDay } from "../swarm-shared/members/roster-model";
import {
  FinishSwarmDialog,
  LimitsDialog,
  StopSwarmDialog,
} from "../swarm-shared/members/swarm-dialogs";

export interface ControlsPreset {
  swarm: SwarmSnapshot;
  initialDialog?: ControlsDialogKind;
  initialLimitsDraft?: LimitsFormDraft;
  initialLimitsErrors?: LimitsFormErrors;
  initialEarlierSwarm?: EarlierSwarmRef | null;
  openOnMountSelector?: string;
  railPreset?: SwarmRailPreset;
}

/**
 * Flat stalled action row on the panel surface with one bottom hairline.
 * The header already carries the sole amber glyph and "Stalled" word, so this row
 * adds neither a second amber mark nor a second statement of the state.
 */
function StalledActionRow({ onMessageLead }: { onMessageLead: () => void }) {
  return (
    <div
      className="flex items-center gap-2.5 border-b border-line bg-canvas px-4 py-2.5"
      data-slot="swarm-stalled-banner"
      data-testid="swarm-stalled-banner"
      role="status"
    >
      <p className="m-0 min-w-0 flex-1 text-small-body leading-snug text-fg">
        No member is working and no question is open.
      </p>
      <Button
        className="shrink-0"
        onClick={onMessageLead}
        size="xs"
        type="button"
        variant="secondary"
      >
        <MessageSquare aria-hidden="true" className="size-3.5" />
        Message lead
      </Button>
    </div>
  );
}

/** Flat action row where the operator raises or removes the spend limit to resume. */
function SpendLimitActionRow({ onRaiseLimit }: { onRaiseLimit: () => void }) {
  return (
    <div
      className="flex items-center gap-2.5 border-b border-line bg-canvas px-4 py-2.5"
      data-slot="swarm-limit-banner"
      data-testid="swarm-limit-banner"
      role="status"
    >
      <p className="m-0 min-w-0 flex-1 text-small-body leading-snug text-fg">
        Raise or remove the spend limit to resume.
      </p>
      <Button
        className="shrink-0"
        onClick={onRaiseLimit}
        size="xs"
        type="button"
        variant="secondary"
      >
        <SlidersHorizontal aria-hidden="true" className="size-3.5" />
        Raise limit
      </Button>
    </div>
  );
}

/** Flat notice marking the read-only earlier-swarm view with short date + full date on hover/focus. */
function EarlierSwarmNotice({
  title,
  finishedAt,
  onReturn,
}: {
  title: string;
  finishedAt?: string;
  onReturn: () => void;
}) {
  return (
    <div
      className="flex items-center gap-2 border-b border-line bg-canvas px-4 py-2 text-micro text-muted-foreground"
      data-slot="swarm-earlier-readonly-bar"
      data-testid="earlier-swarm-readonly-bar"
      role="status"
    >
      <Pill className="shrink-0" size="xs" tone="neutral">
        Read-only
      </Pill>
      <span className="min-w-0 flex-1 truncate">
        Earlier swarm: <span className="font-medium text-fg-strong">{title}</span>
        {finishedAt ? (
          <>
            {" · Finished "}
            <Tooltip>
              <TooltipTrigger
                render={
                  <time
                    className="cursor-default rounded-xxs text-subtle tabular-nums outline-none focus-visible:shadow-focus-ring"
                    dateTime={finishedAt}
                    tabIndex={0}
                  />
                }
              >
                {formatShortMonthDay(finishedAt)}
              </TooltipTrigger>
              <TooltipContent>
                <Time iso={finishedAt} mode="absolute" />
              </TooltipContent>
            </Tooltip>
          </>
        ) : null}
      </span>
      <Button
        className="shrink-0"
        onClick={onReturn}
        size="xs"
        type="button"
        variant="quiet"
      >
        <ArrowLeft aria-hidden="true" className="size-3" />
        Current swarm
      </Button>
    </div>
  );
}

export function ControlsScreen({ preset }: { preset: ControlsPreset }) {
  useOpenOnMount(preset.openOnMountSelector);

  const state = useControlsState({
    swarm: preset.swarm,
    initialDialog: preset.initialDialog,
    initialLimitsDraft: preset.initialLimitsDraft,
    initialLimitsErrors: preset.initialLimitsErrors,
    initialEarlierSwarm: preset.initialEarlierSwarm,
  });

  const swarm = state.activeSwarm;
  const isStalled = swarm.state === "stalled";
  const isPausedAtLimit = swarm.state === "paused" && swarm.pauseCause === "limit_reached";
  const waitingRows = selectWaitingChains(swarm.members);
  const queueItems = state.queue.items.filter(item => {
    if (isStalled && item.kind === "stall") return false;
    if (isPausedAtLimit && item.kind === "limit_reached") return false;
    return true;
  });
  const showAttentionQueue =
    swarm.state !== "finished" &&
    (queueItems.length > 0 || (!isStalled && !isPausedAtLimit));

  const handleAttentionAction = (item: SwarmAttentionItem) => {
    if (item.kind === "limit_reached" || item.kind === "failed_add") {
      state.openLimits();
      return;
    }
    toast(`${item.title} handled.`);
  };

  const panel = (
    <SwarmPanel
      headerDensity="full"
      headerProps={{
        onFinishSwarm: () => state.setDialog("finish"),
        onMessageEveryone: () => goToDraft("swarm-07-messages", "compose-mention"),
        onOpenLimits: state.openLimits,
        onOpenWakes: () => goToDraft("swarm-07-messages", "not-woken"),
        onPauseToggle: state.togglePause,
        onSelectBucket: state.setSelectedBucket,
        onSelectEarlierSwarm: state.selectEarlierSwarm,
        onSelectMember: () => goToDraft("swarm-08-members"),
        onStopSwarm: () => state.setDialog("stop"),
        readOnlyEarlier: state.isReadOnlyEarlier,
        selectedBucket: state.selectedBucket,
      }}
      onClose={() => state.setPanelOpen(false)}
      swarm={swarm}
      tab="overview"
    >
      {state.isReadOnlyEarlier ? (
        <EarlierSwarmNotice
          finishedAt={swarm.finishedAt}
          onReturn={state.returnToCurrentSwarm}
          title={swarm.title}
        />
      ) : null}

      {isStalled ? (
        <StalledActionRow onMessageLead={() => goToDraft("swarm-07-messages", "compose-mention")} />
      ) : null}

      {isPausedAtLimit ? <SpendLimitActionRow onRaiseLimit={state.openLimits} /> : null}

      <div className="flex flex-col gap-5 px-4 py-4">
        {showAttentionQueue ? (
          <AttentionQueue
            announcement={state.queue.announcement}
            drafts={state.queue.drafts}
            highlightedId={state.highlightedAttentionId}
            items={queueItems}
            onAction={handleAttentionAction}
            onAnswer={state.queue.answerItem}
            onDraftChange={state.queue.setDraft}
            onHoverItem={state.setHighlightedAttentionId}
            onRetry={state.queue.retryItem}
            onSelectOpen={state.queue.setOpenId}
            openId={state.queue.openId}
          />
        ) : null}

        {swarm.pulseEvents.length > 0 ? (
          <ActivityPulse
            events={swarm.pulseEvents}
            highlightedAttentionId={state.highlightedAttentionId}
            onHoverAttention={state.setHighlightedAttentionId}
            onSelectEvent={event => {
              if (event.attentionId) state.queue.setOpenId(event.attentionId);
              else if (event.messageSeq) goToDraft("swarm-07-messages", "citation-jump");
            }}
          />
        ) : null}

        <GroupProgressList
          assignments={swarm.assignments}
          groups={swarm.groups}
          members={swarm.members}
          onClearFilter={() => state.setSelectedBucket(null)}
          selectedBucket={state.selectedBucket}
        />

        {waitingRows.length > 0 ? (
          <WaitingChain
            onSelectMember={() => goToDraft("swarm-08-members")}
            rows={waitingRows}
          />
        ) : null}
      </div>
    </SwarmPanel>
  );

  const dialogs = (
    <>
      <StopSwarmDialog
        onConfirm={state.confirmStopSwarm}
        onOpenChange={open => {
          if (!open) state.setDialog(null);
        }}
        open={state.dialog === "stop"}
      />
      <FinishSwarmDialog
        members={swarm.members}
        onConfirm={state.confirmFinishSwarm}
        onOpenChange={open => {
          if (!open) state.setDialog(null);
        }}
        open={state.dialog === "finish"}
      />
      <LimitsDialog
        currentUsageTokens={swarm.usage.totalTokens}
        draft={state.limitsDraft}
        errors={state.limitsErrors}
        liveMemberCount={state.liveMemberCount}
        onDraftChange={state.updateLimitsDraft}
        onOpenChange={open => {
          if (!open) state.setDialog(null);
        }}
        onSubmit={state.submitLimits}
        open={state.dialog === "limits"}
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
      swarm={swarm}
    />
  );
}
