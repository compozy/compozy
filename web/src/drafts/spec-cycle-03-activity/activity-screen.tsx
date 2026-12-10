import { ActivityLog, Disclosure, Empty, HelpTip, StateGlyph } from "@compozy/ui";
import { RotateCcw } from "@compozy/ui/icons";

import type { ActivityDataset } from "../spec-cycle-shared/fixtures/activity";
import type { SpecCycleSnapshot } from "../spec-cycle-shared/model";
import { SpecFilesDialog } from "../spec-cycle-shared/spec-files-dialog";
import { SpecCyclePanel } from "../spec-cycle-shared/spec-panel";
import { SpecWindow } from "../spec-cycle-shared/spec-window";
import {
  activityStorySentence,
  buildActivityHistoryEntries,
  buildLiveActivityItems,
  formatActivityClock,
  type LiveActivityItem,
} from "./activity-story";
import { ActivityTimelineSection, type ActivityReplay } from "./activity-timeline";
import { useActivityReplay } from "./hooks/use-activity-replay";

const MAX_RECENT_HISTORY = 6;

export interface ActivityPreset {
  snapshot: SpecCycleSnapshot;
  dataset: ActivityDataset | null;
  initialCursor?: number;
  defaultInspectedSpanId?: string | null;
  highlightNote?: string;
}

function RightNowSection({ items }: { items: readonly LiveActivityItem[] }) {
  if (items.length === 0) return null;
  return (
    <section aria-label="Right now" className="flex flex-col gap-3" data-slot="activity-right-now">
      <div className="flex items-center gap-1">
        <h3 className="m-0 text-meta font-medium text-muted-foreground">Right now</h3>
        <HelpTip label="About current activity">
          Parts currently being built or reviewed in parallel right now.
        </HelpTip>
      </div>

      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {items.map(item => (
          <li
            className="flex min-h-11 items-start gap-3 rounded-lg border border-line-soft bg-canvas px-3.5 py-2.5"
            key={item.id}
          >
            <span className="mt-1 shrink-0">
              <StateGlyph
                size="sm"
                state={item.kind === "attention" ? "attention" : "running"}
                still={item.kind === "attention"}
              />
            </span>
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="flex min-w-0 items-start justify-between gap-2">
                <span className="min-w-0 flex-1 text-small-body leading-snug font-medium text-fg-strong">
                  {item.title}
                </span>
                {item.badge ? (
                  <span className="mt-0.5 shrink-0 whitespace-nowrap rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs font-normal text-muted-foreground">
                    {item.badge}
                  </span>
                ) : null}
              </span>
              <span className="truncate text-xs text-muted-foreground">{item.subtitle}</span>
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

function ActivityHistorySection({
  dataset,
  snapshot,
  cursorMs,
  isMidReplay,
}: {
  dataset: ActivityDataset;
  snapshot: SpecCycleSnapshot;
  cursorMs: number;
  isMidReplay: boolean;
}) {
  const allHistory = buildActivityHistoryEntries(snapshot, dataset, cursorMs);
  const recentHistory = allHistory.slice(-MAX_RECENT_HISTORY);
  const earlierHistory = allHistory.slice(0, Math.max(0, allHistory.length - MAX_RECENT_HISTORY));

  return (
    <div className="flex flex-col gap-3">
      <ActivityLog
        entries={recentHistory}
        headerAccessory={
          <HelpTip label="About activity history">
            A chronological story of completed steps and fixes. Side rails show parallel work
            forking off and joining back when finished. Click any line for technical details.
          </HelpTip>
        }
        summary={isMidReplay ? `Up to ${formatActivityClock(cursorMs)}` : undefined}
        title="History"
      />

      {earlierHistory.length > 0 ? (
        <Disclosure
          label={`Show earlier activity (${earlierHistory.length})`}
          size="sm"
          variant="inline"
        >
          <ActivityLog entries={earlierHistory} />
        </Disclosure>
      ) : null}
    </div>
  );
}

function ActivityTechnicalDetails({ dataset }: { dataset: ActivityDataset }) {
  return (
    <Disclosure
      label={
        <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
          <span className="text-small-body font-medium text-fg-2">Technical details</span>
          <span className="truncate text-xs font-normal text-subtle tabular-nums">
            {dataset.lanes.length} sessions & models
          </span>
        </span>
      }
      size="md"
      variant="framed"
    >
      <dl className="m-0 grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-2 p-4 text-meta">
        {dataset.lanes.map(lane => (
          <div className="contents" key={lane.id}>
            <dt className="truncate text-fg">{lane.title}</dt>
            <dd className="m-0 shrink-0 text-right text-subtle">{lane.subtitle}</dd>
          </div>
        ))}
      </dl>
    </Disclosure>
  );
}

function ActivityDatasetBody({
  preset,
  dataset,
  replay,
  isMidReplay,
}: {
  preset: ActivityPreset;
  dataset: ActivityDataset;
  replay: ActivityReplay;
  isMidReplay: boolean;
}) {
  const fromMs = Date.parse(dataset.range.from);
  const toMs = Date.parse(dataset.range.to);
  const cursorMs = Math.round(fromMs + (toMs - fromMs) * replay.cursor);

  return (
    <>
      <RightNowSection items={buildLiveActivityItems(preset.snapshot, dataset, cursorMs)} />
      <ActivityTimelineSection
        cursorMs={cursorMs}
        dataset={dataset}
        defaultInspectedSpanId={preset.defaultInspectedSpanId}
        highlightNote={preset.highlightNote}
        replay={replay}
      />
      <ActivityHistorySection
        cursorMs={cursorMs}
        dataset={dataset}
        isMidReplay={isMidReplay}
        snapshot={preset.snapshot}
      />
      <ActivityTechnicalDetails dataset={dataset} />
    </>
  );
}

/**
 * Activity tab (`spec-cycle-03-activity`): plain-language story sentence, "Right now"
 * active builders & waiting decisions, always-visible `LaneChart` parallel timeline with
 * replay scrubber (plain part lane labels; model names in span detail on click),
 * chronological `ActivityLog` history (latest 6 + "Show earlier activity"), and collapsed
 * `Technical details` for session & model metadata.
 */
export function ActivityScreen({ preset }: { preset: ActivityPreset }) {
  const replay = useActivityReplay(preset.initialCursor ?? 1);
  const { dataset } = preset;
  const isMidReplay = replay.cursor < 0.96;

  return (
    <SpecWindow
      onPanelOpenChange={replay.setPanelOpen}
      overlay={
        <SpecFilesDialog
          files={preset.snapshot.files}
          onOpenChange={replay.setFilesOpen}
          open={replay.filesOpen}
          slug={preset.snapshot.slug}
          title={preset.snapshot.title}
        />
      }
      panel={
        <SpecCyclePanel
          activeTab="activity"
          onClose={() => replay.setPanelOpen(false)}
          onOpenFiles={() => replay.setFilesOpen(true)}
          snapshot={preset.snapshot}
        >
          <div
            className="@container/spec-activity flex flex-col gap-7 px-4 py-5 @min-[26rem]/spec-activity:px-6"
            data-testid="spec-activity-body"
          >
            <p className="m-0 text-body leading-relaxed text-fg" data-testid="spec-activity-story">
              {activityStorySentence(preset.snapshot, dataset, isMidReplay)}
            </p>

            {dataset ? (
              <ActivityDatasetBody
                dataset={dataset}
                isMidReplay={isMidReplay}
                preset={preset}
                replay={replay}
              />
            ) : (
              <Empty
                description="Live updates appear here once the first part begins building."
                icon={RotateCcw}
                size="compact"
                title="No activity yet"
              />
            )}
          </div>
        </SpecCyclePanel>
      }
      panelOpen={replay.panelOpen}
      snapshot={preset.snapshot}
    />
  );
}
