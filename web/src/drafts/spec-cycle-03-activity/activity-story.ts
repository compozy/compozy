import type { ActivityLogEntry } from "@compozy/ui";

import type {
  ActivityDataset,
  ActivityEventRow,
  ActivityLaneFixture,
} from "../spec-cycle-shared/fixtures/activity";
import { selectSpecCounts } from "../spec-cycle-shared/fixtures/snapshots";
import type { SpecCycleSnapshot, SpecSlice } from "../spec-cycle-shared/model";

/** Matches `lane-chart-axis.ts` `CLOCK_FORMATTER` so story feed, axis, and scrubber share one clock. */
const CLOCK_FORMAT = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

export function formatActivityClock(ms: number): string {
  return Number.isFinite(ms) ? CLOCK_FORMAT.format(new Date(ms)) : "";
}

export interface LiveActivityItem {
  id: string;
  kind: "attention" | "running";
  title: string;
  subtitle: string;
  badge?: string;
}

/** One plain-language sentence answering what happened and whether you need to act. */
export function activityStorySentence(
  snapshot: SpecCycleSnapshot,
  dataset: ActivityDataset | null,
  replayMid: boolean
): string {
  const counts = selectSpecCounts(snapshot);
  if (!dataset) {
    return "Activity appears here once building starts. Right now the spec is still being drafted.";
  }
  if (replayMid) {
    return "Replaying the run from the midpoint. Drag the timeline below to inspect earlier steps.";
  }
  if (snapshot.state === "delivered") {
    return `All ${counts.slicesTotal} parts finished building, passed review, and shipped. Nothing is running now.`;
  }
  if (snapshot.state === "review") {
    return "Two reviewers are checking the combined work in the second round after one fix landed.";
  }
  if (snapshot.stateWord === "Fixing") {
    return "Three parts went back for quick fixes before combining, and one fix is wrapping up now.";
  }
  if (snapshot.totalChildSessions && snapshot.totalChildSessions > counts.liveSessions) {
    return `${counts.liveSessions} builders are active right now across ${snapshot.totalChildSessions} total sessions. Nothing needs your input.`;
  }
  return `${counts.liveSessions} builders are working in parallel while ${counts.slicesIntegrated} finished parts have already landed.`;
}

/** Collects currently active builders, reviewers, and waiting decisions for the Level 2 "Right now" group. */
export function buildLiveActivityItems(
  snapshot: SpecCycleSnapshot,
  dataset: ActivityDataset,
  cursorMs: number
): LiveActivityItem[] {
  if (snapshot.state === "delivered") return [];
  const endMs = Date.parse(dataset.range.to);
  if (cursorMs < endMs - 30_000) return [];

  const items: LiveActivityItem[] = [];

  for (const ask of snapshot.attention) {
    if (ask.status === "answered") continue;
    items.push({
      id: `ask-${ask.id}`,
      kind: "attention",
      title: ask.title,
      subtitle: ask.sourceLabel,
      badge: "Needs you",
    });
  }

  const laneById = new Map<string, ActivityLaneFixture>();
  for (const lane of dataset.lanes) {
    if (!laneById.has(lane.id)) laneById.set(lane.id, lane);
  }
  const sliceByLowerId = new Map<string, SpecSlice>();
  for (const slice of snapshot.slices) {
    const key = slice.id.toLowerCase();
    if (!sliceByLowerId.has(key)) sliceByLowerId.set(key, slice);
  }

  for (const span of dataset.spans) {
    if (span.tone !== "running") continue;
    if (span.lane === "conductor") continue;
    const lane = laneById.get(span.lane);
    const slice = sliceByLowerId.get(span.lane.toLowerCase());
    const title = slice
      ? slice.scope
      : lane
        ? lane.title.replace(/^S\d+\s+/, "")
        : (span.label ?? span.tone);
    items.push({
      id: `live-${span.id}`,
      kind: "running",
      title,
      subtitle: span.note ?? (lane?.role === "reviewer" ? "Checking changes" : "Building"),
    });
  }

  return items;
}

function plainPartName(snapshot: SpecCycleSnapshot, sliceId?: string): string | undefined {
  if (!sliceId) return undefined;
  const slice = snapshot.slices.find(item => item.id === sliceId);
  return slice?.shortScope ?? sliceId;
}

function toHistoryEntry(ev: ActivityEventRow, snapshot: SpecCycleSnapshot): ActivityLogEntry {
  const timeLabel = formatActivityClock(Date.parse(ev.at));
  const partName = plainPartName(snapshot, ev.sliceId);
  const technical = ev.sliceId ? `${ev.sliceId}: ${ev.summary}` : ev.summary;

  if (ev.kind === "dispatch") {
    return {
      id: ev.id,
      action: "Started building",
      subject: partName,
      thread: ev.sliceId,
      timeLabel,
      detail: technical,
    };
  }
  if (ev.kind === "send_back") {
    const colonIdx = ev.summary.indexOf(":");
    const reason = colonIdx > 0 ? ev.summary.slice(colonIdx + 1).trim() : ev.summary;
    return {
      id: ev.id,
      action: "Sent back for a fix:",
      subject: partName,
      quote: reason,
      thread: ev.sliceId,
      timeLabel,
      detail: technical,
    };
  }
  if (ev.kind === "integrate") {
    return {
      id: ev.id,
      action: "Landed",
      subject: partName,
      after: "onto the shared branch",
      merges: ev.sliceId ? [ev.sliceId] : undefined,
      timeLabel,
      detail: technical,
    };
  }
  if (ev.kind === "decision") {
    return {
      id: ev.id,
      action: "Asked for your decision on",
      subject: partName ?? "large exports",
      status: "attention",
      timeLabel,
      detail: technical,
    };
  }
  return {
    id: ev.id,
    actor: ev.actor === "Conductor" ? undefined : ev.actor,
    action: ev.summary.replace(/\bslices\b/gi, "parts"),
    timeLabel,
    detail: technical,
  };
}

/**
 * Builds the chronological history entries for `ActivityLog`. Ensures a main-rail root
 * entry exists whenever the first visible event sits on a side thread so every parallel
 * rail forks cleanly from lane 0.
 */
export function buildActivityHistoryEntries(
  snapshot: SpecCycleSnapshot,
  dataset: ActivityDataset,
  cursorMs: number
): ActivityLogEntry[] {
  const entries: ActivityLogEntry[] = [];
  for (const ev of dataset.events) {
    if (Date.parse(ev.at) <= cursorMs) entries.push(toHistoryEntry(ev, snapshot));
  }

  if (entries.length > 0 && entries[0]?.thread) {
    entries.unshift({
      id: "hist-plan-start",
      action: "Approved the build plan and started work",
      timeLabel: formatActivityClock(Date.parse(dataset.range.from)),
    });
  }

  return entries;
}
