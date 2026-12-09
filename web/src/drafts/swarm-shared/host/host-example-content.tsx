/**
 * Example extension panel views used inside the generic host prototypes.
 * Renders the primary example extension via `SwarmPanel`, exports its header/tabs/body parts
 * for `PanelFrame`-backed S3 `crashed` / `reconnecting` states, and provides the secondary
 * `Trace` panel for S1 `two-panels`.
 */
import { Activity } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Eyebrow,
  Markdown,
  Metric,
  MetricGrid,
  StackedProgress,
  StateGlyph,
  toast,
} from "@compozy/ui";

import { ActivityPulse } from "../activity-pulse";
import { AttentionQueue } from "../attention-queue";
import { NORMAL_MESSAGES } from "../fixtures/messages";
import {
  selectAssignmentsByGroup,
  selectCounts,
  selectLiveMembers,
  selectWaitingChains,
} from "../fixtures/selectors";
import { useOverviewState } from "../hooks/use-overview-state";
import { MemberRow } from "../member-row";
import type { SwarmSnapshot } from "../model";
import { PanelFrame, type PanelFrameTab } from "../panel-frame";
import { SwarmHeader } from "../swarm-header";
import { SwarmPanel } from "../swarm-panel";
import { swarmPanelTabs, type SwarmTabId } from "../swarm-tabs";
import { dayDividerLabel, dayKeyForIso, FeedClockTime } from "../swarm-time";
import { WaitingChain } from "../waiting-chain";

function CompactGroupSummary({ swarm }: { swarm: SwarmSnapshot }) {
  const grouped = selectAssignmentsByGroup(swarm.groups, swarm.assignments);
  const finishedTotal = swarm.assignments.filter(item => item.state === "finished").length;

  return (
    <section aria-label="Assignments" className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-muted-foreground">Assignments</Eyebrow>
        <span className="text-micro text-subtle tabular-nums">
          {finishedTotal} of {swarm.assignments.length} finished
        </span>
      </div>
      <div className="flex flex-col gap-3">
        {grouped.map(entry => (
          <div className="flex flex-col gap-1.5" key={entry.group.id}>
            <div className="flex items-center justify-between gap-2 text-small-body">
              <span className="truncate font-medium text-fg-strong">{entry.group.title}</span>
              <span className="shrink-0 text-micro text-subtle tabular-nums">
                {entry.finishedCount} of {entry.assignments.length} finished
              </span>
            </div>
            <StackedProgress
              ariaLabel={`${entry.group.title}: ${entry.finishedCount} of ${entry.assignments.length} finished`}
              segments={[
                { value: entry.finishedCount, tone: "neutral", label: "Finished" },
                { value: entry.failedCount, tone: "destructive", label: "Failed" },
              ]}
              total={entry.assignments.length}
            />
          </div>
        ))}
      </div>
    </section>
  );
}

export function ExampleTabContent({
  swarm,
  tab,
  middleBlockOverride,
}: {
  swarm: SwarmSnapshot;
  tab: SwarmTabId;
  middleBlockOverride?: ReactNode;
}) {
  const { liveSwarm, queue, highlightedAttentionId, setHighlightedAttentionId } = useOverviewState(
    swarm,
    false
  );
  const waitingRows = selectWaitingChains(liveSwarm.members);
  const liveMembers = selectLiveMembers(liveSwarm.members);

  if (tab === "messages") {
    const recent = NORMAL_MESSAGES.slice(-6);
    return (
      <div className="flex flex-col gap-3.5 px-4 py-3">
        {recent.map((msg, idx) => {
          const prev = idx > 0 ? recent[idx - 1] : undefined;
          const showDay = !prev || dayKeyForIso(prev.time) !== dayKeyForIso(msg.time);
          return (
            <div className="flex flex-col gap-2" key={msg.id}>
              {showDay ? (
                <div className="flex items-center gap-2 py-0.5 text-micro text-subtle">
                  <span className="h-px flex-1 bg-line-soft" />
                  <span>{dayDividerLabel(msg.time)}</span>
                  <span className="h-px flex-1 bg-line-soft" />
                </div>
              ) : null}
              <article className="flex flex-col gap-1">
                <div className="flex items-center gap-2 text-micro">
                  <span className="font-mono text-subtle">#{msg.seq}</span>
                  <span className="font-medium text-fg-strong">{msg.author.name}</span>
                  <FeedClockTime className="ml-auto text-subtle" iso={msg.time} />
                </div>
                <Markdown className="text-transcript-body text-fg" compact="relaxed">
                  {msg.text}
                </Markdown>
              </article>
            </div>
          );
        })}
      </div>
    );
  }

  if (tab === "members") {
    return (
      <div className="flex flex-col gap-0.5 px-3 py-2">
        {liveMembers.map(member => (
          <MemberRow
            key={member.id}
            member={member}
            onSelect={selected => toast.message(`${selected.name}: ${selected.statusLine}`)}
          />
        ))}
      </div>
    );
  }

  if (tab === "activity" || tab === "progress") {
    return (
      <div className="flex flex-col gap-4 px-4 py-4">
        <ActivityPulse
          events={liveSwarm.pulseEvents}
          highlightedAttentionId={highlightedAttentionId}
          onHoverAttention={setHighlightedAttentionId}
        />
        <CompactGroupSummary swarm={liveSwarm} />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4 px-4 py-4">
      <AttentionQueue
        announcement={queue.announcement}
        drafts={queue.drafts}
        highlightedId={highlightedAttentionId}
        items={queue.items}
        onAction={item => toast.message(`${item.title} handled.`)}
        onAnswer={queue.answerItem}
        onDraftChange={queue.setDraft}
        onHoverItem={setHighlightedAttentionId}
        onRetry={queue.retryItem}
        onSelectOpen={queue.setOpenId}
        openId={queue.openId}
      />

      {middleBlockOverride ??
        (liveSwarm.pulseEvents.length > 0 ? (
          <ActivityPulse
            events={liveSwarm.pulseEvents}
            highlightedAttentionId={highlightedAttentionId}
            onHoverAttention={setHighlightedAttentionId}
            onSelectEvent={event => {
              if (event.attentionId) queue.setOpenId(event.attentionId);
            }}
          />
        ) : null)}

      <CompactGroupSummary swarm={liveSwarm} />

      {waitingRows.length > 0 ? (
        <WaitingChain
          onSelectMember={name => toast.message(`Member: ${name}`)}
          rows={waitingRows}
        />
      ) : null}
    </div>
  );
}

export function ExampleExtensionPanel({
  swarm,
  activeTab: controlledTab,
  onTabChange,
  onClose,
  middleBlockOverride,
}: {
  swarm: SwarmSnapshot;
  activeTab?: SwarmTabId;
  onTabChange?: (tab: SwarmTabId) => void;
  onClose?: () => void;
  middleBlockOverride?: ReactNode;
}) {
  const [innerTab, setInnerTab] = useState<SwarmTabId>("overview");
  const tab = controlledTab ?? innerTab;
  const handleTab = (next: SwarmTabId) => {
    setInnerTab(next);
    onTabChange?.(next);
  };

  return (
    <SwarmPanel onClose={onClose} onTabChange={handleTab} swarm={swarm} tab={tab}>
      <ExampleTabContent middleBlockOverride={middleBlockOverride} swarm={swarm} tab={tab} />
    </SwarmPanel>
  );
}

/** Header, tabs, and body slots wired into `PanelFrame` for `crashed` and `reconnecting`. */
export function useExamplePanelFrameSlots(swarm: SwarmSnapshot) {
  const [tab, setTab] = useState<SwarmTabId>("overview");
  const counts = selectCounts(swarm);
  const tabs: readonly PanelFrameTab<string>[] = swarmPanelTabs({
    unreadMessages: swarm.unreadMessages,
    liveMembers: counts.live,
  });

  return {
    panelHeader: <SwarmHeader density={tab === "overview" ? "full" : "condensed"} swarm={swarm} />,
    panelTabs: tabs,
    activePanelTab: tab,
    onPanelTabChange: (next: string) => setTab(next as SwarmTabId),
    panelBody: <ExampleTabContent swarm={swarm} tab={tab} />,
  };
}

/** Second example extension panel (`metrics` / `Trace`) for S1 `two-panels`. */
export function SecondaryExtensionPanel({ onClose }: { onClose?: () => void }) {
  return (
    <PanelFrame
      icon={<Activity aria-hidden="true" className="size-4" />}
      onClose={onClose}
      title="Trace"
    >
      <div className="flex flex-col gap-4 px-4 py-4">
        <MetricGrid columns={2}>
          <Metric label="Spans" value="142" />
          <Metric label="Slow queries" value="2" />
        </MetricGrid>
        <section className="flex flex-col gap-2">
          <Eyebrow className="text-muted-foreground">Recent spans</Eyebrow>
          <ul className="m-0 flex list-none flex-col gap-0.5 p-0">
            {[
              {
                id: "sp-1",
                name: "postgres.query ledger_entries",
                ms: "148 ms",
                state: "attention" as const,
              },
              { id: "sp-2", name: "rpc.post_message #42", ms: "19 ms", state: "done" as const },
              { id: "sp-3", name: "worktree.status backfill", ms: "31 ms", state: "done" as const },
            ].map(span => (
              <li className="flex h-10 items-center gap-2 text-small-body" key={span.id}>
                <StateGlyph size="sm" state={span.state} still />
                <span className="min-w-0 flex-1 truncate font-mono text-micro text-fg">
                  {span.name}
                </span>
                <span className="shrink-0 text-micro text-subtle tabular-nums">{span.ms}</span>
              </li>
            ))}
          </ul>
        </section>
      </div>
    </PanelFrame>
  );
}
