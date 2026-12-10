import type { ReactNode } from "react";

import {
  ActivityLog,
  BranchGraph,
  ChecksTrack,
  ConflictMatrix,
  CriticalPath,
  DagNodeCard,
  FindingsPanel,
  LaneChart,
  Metric,
  MetricGrid,
  RunTransit,
  StackedProgress,
  StageTrack,
  TickMeter,
} from "@compozy/ui";

import { RUNNING_ACTIVITY } from "../spec-cycle-shared/fixtures/activity";
import { DELIVERY_CI_RED } from "../spec-cycle-shared/fixtures/delivery";
import {
  CONFLICT_COLUMNS,
  CONFLICT_FILES,
  INTEGRATING_COMMITS,
} from "../spec-cycle-shared/fixtures/integration";
import { REVIEW_ACTORS_ACTIVE, REVIEW_FINDINGS_OPEN } from "../spec-cycle-shared/fixtures/review";
import { RUNNING_SPEC, sliceStateToCriticalStatus } from "../spec-cycle-shared/fixtures/snapshots";

export type CatalogFilter =
  | "all"
  | "stage-track"
  | "critical-path"
  | "budget-meter"
  | "dag"
  | "branch-graph"
  | "findings"
  | "checks-and-transit";

export interface BlockCatalogEntry {
  id: string;
  title: string;
  description: string;
  kind: string;
  componentName: string;
  affectuiSource: string;
  fallbackKind: string;
  groups: readonly CatalogFilter[];
  schemaJson: string;
  renderLive: () => ReactNode;
  renderFallback: () => ReactNode;
}

function SimpleFallbackList({
  rows,
}: {
  rows: readonly { id: string; label: string; value: string }[];
}) {
  return (
    <ul className="m-0 flex list-none flex-col divide-y divide-line-soft rounded-lg border border-line bg-canvas p-0 text-meta">
      {rows.map(row => (
        <li className="flex min-h-10 items-center justify-between gap-2 px-3 py-2" key={row.id}>
          <span className="truncate text-fg">{row.label}</span>
          <span className="shrink-0 text-xs text-subtle tabular-nums">{row.value}</span>
        </li>
      ))}
    </ul>
  );
}

export const BLOCK_CATALOG_ENTRIES: readonly BlockCatalogEntry[] = [
  {
    id: "stage_track",
    title: "Stage progress",
    description:
      "Shows ordered lifecycle stages along a continuous rail with a single folded fix arc.",
    kind: "stage_track",
    componentName: "StageTrack",
    affectuiSource: "agent-roadmap-clean.tsx",
    fallbackKind: "progress",
    groups: ["all", "stage-track"],
    schemaJson: `{
  "kind": "stage_track",
  "stages": [{ "id": "build", "label": "Build", "status": "running" }],
  "loops": [{ "id": "sb-1", "from": "integrate", "to": "build", "count": 2 }]
}`,
    renderLive: () => <StageTrack loops={RUNNING_SPEC.sendBacks} stages={RUNNING_SPEC.phases} />,
    renderFallback: () => (
      <StackedProgress
        ariaLabel="Lifecycle progress"
        segments={[
          { label: "Done", tone: "success", value: 2 },
          { label: "In progress", tone: "neutral", value: 2 },
          { label: "Up next", tone: "subtle", value: 2 },
        ]}
        total={6}
      />
    ),
  },
  {
    id: "critical_path",
    title: "Path to finish",
    description:
      "Highlights which linked steps determine overall completion time across parallel lanes.",
    kind: "critical_path",
    componentName: "CriticalPath",
    affectuiSource: "critical-path-clean.tsx",
    fallbackKind: "list",
    groups: ["all", "critical-path"],
    schemaJson: `{
  "kind": "critical_path",
  "lanes": [{ "id": "backend", "label": "Backend" }],
  "spans": [{ "id": "S5", "code": "S5", "shortLabel": "Queue", "lane": "backend", "deps": ["S2"] }]
}`,
    renderLive: () => (
      <CriticalPath
        lanes={[
          { id: "backend", label: "Backend" },
          { id: "frontend", label: "Interface" },
          { id: "docs", label: "Guide" },
        ]}
        spans={RUNNING_SPEC.slices.map(s => ({
          id: s.id,
          code: s.id,
          shortLabel: s.shortScope,
          label: s.scope,
          lane: s.layer,
          status: sliceStateToCriticalStatus(s.state),
          durationMs: s.durationMs,
          estimatedSlot: s.estimatedSlot,
          deps: s.dependsOn,
          detail: s.statusLine,
        }))}
        title=""
      />
    ),
    renderFallback: () => (
      <SimpleFallbackList
        rows={RUNNING_SPEC.slices.slice(0, 5).map(s => ({
          id: s.id,
          label: s.scope,
          value: s.state,
        }))}
      />
    ),
  },
  {
    id: "budget_meter",
    title: "Usage meter",
    description: "Breaks down token usage and spend by role against an optional budget limit.",
    kind: "budget_meter",
    componentName: "TickMeter + NumberTicker",
    affectuiSource: "agent-time-split-clean.tsx + usage-meter-clean.tsx",
    fallbackKind: "metric_grid + progress",
    groups: ["all", "budget-meter"],
    schemaJson: `{
  "kind": "budget_meter",
  "total": 1140000,
  "limit": 1500000,
  "complete": true,
  "segments": [{ "id": "impl", "label": "Building", "value": 940000 }]
}`,
    renderLive: () => (
      <TickMeter
        complete
        limit={1_500_000}
        limitLabel="1.5M"
        live
        segments={[
          {
            id: "impl",
            label: "Building",
            value: 940_000,
            formatted: "940k",
            secondary: "$11.40",
            tone: "strong",
          },
          {
            id: "cond",
            label: "Coordinating",
            value: 200_000,
            formatted: "200k",
            secondary: "$2.40",
            tone: "soft",
          },
        ]}
        summaryNote="$13.80"
        totalLabel="1.14M"
      />
    ),
    renderFallback: () => (
      <MetricGrid columns={3}>
        <Metric label="Used" value="1.14M" />
        <Metric label="Limit" value="1.5M" />
        <Metric label="Cost" value="$13.80" />
      </MetricGrid>
    ),
  },
  {
    id: "dag",
    title: "Dependency node card",
    description:
      "Readable node card for dependency graphs, keeping status and title clear at 13 px.",
    kind: "dag",
    componentName: "DagNodeCard (+ host React Flow)",
    affectuiSource: "agent-crew-clean.tsx + petri-net-clean.tsx",
    fallbackKind: "graph",
    groups: ["all", "dag"],
    schemaJson: `{
  "kind": "dag",
  "nodes": [{ "id": "S5", "title": "Queue", "group": "Backend", "critical": true }],
  "edges": [{ "from": "S2", "to": "S5", "critical": true }]
}`,
    renderLive: () => (
      <div className="flex flex-wrap gap-3">
        <DagNodeCard critical group="Backend" returns={1} status="done" title="Writer" />
        <DagNodeCard critical group="Backend" selected status="running" title="Queue" />
      </div>
    ),
    renderFallback: () => (
      <SimpleFallbackList
        rows={[
          { id: "e1", label: "Schema -> Writer", value: "Key path" },
          { id: "e2", label: "Writer -> Queue", value: "Key path" },
        ]}
      />
    ),
  },
  {
    id: "activity_log",
    title: "Activity log",
    description:
      "Chronological plain-language story with parallel side rails that fork and merge back in.",
    kind: "activity_log",
    componentName: "ActivityLog",
    affectuiSource: "agent-activity-log-clean.tsx",
    fallbackKind: "timeline",
    groups: ["all", "dag"],
    schemaJson: `{
  "kind": "activity_log",
  "entries": [{ "id": "e1", "action": "Landed", "subject": "Writer", "merges": ["S2"], "timeLabel": "13:08" }]
}`,
    renderLive: () => (
      <ActivityLog
        entries={[
          { id: "cat-0", action: "Approved the build plan and started work", timeLabel: "12:50" },
          {
            id: "cat-1",
            action: "Started building",
            subject: "Writer",
            thread: "s2",
            timeLabel: "12:54",
          },
          {
            id: "cat-2",
            action: "Sent back for a fix:",
            subject: "Writer",
            quote: "Added 16 MiB chunk flush check.",
            thread: "s2",
            timeLabel: "13:03",
          },
          {
            id: "cat-3",
            action: "Landed",
            subject: "Writer",
            after: "onto the shared branch",
            merges: ["s2"],
            timeLabel: "13:08",
          },
        ]}
      />
    ),
    renderFallback: () => (
      <SimpleFallbackList
        rows={[
          { id: "f1", label: "Started building Writer", value: "12:54" },
          { id: "f2", label: "Landed Writer onto the shared branch", value: "13:08" },
        ]}
      />
    ),
  },
  {
    id: "lanes",
    title: "Parallel timeline",
    description:
      "Multi-lane timeline with cross-lane connectors, milestones, and replay scrubbing.",
    kind: "lanes (extends timeline)",
    componentName: "LaneChart (arcs + milestones)",
    affectuiSource: "agent-lanes-clean.tsx + handoff-swimlanes-clean.tsx",
    fallbackKind: "timeline",
    groups: ["all", "dag"],
    schemaJson: `{
  "kind": "lanes",
  "lanes": [{ "id": "s5", "title": "Queue" }],
  "arcs": [{ "id": "sb-s5", "fromLane": "conductor", "toLane": "s5", "kind": "return" }]
}`,
    renderLive: () => (
      <LaneChart
        arcs={RUNNING_ACTIVITY.arcs.slice(0, 2)}
        axisCaption="3 lanes"
        lanes={RUNNING_ACTIVITY.lanes
          .slice(0, 3)
          .map(l => ({ id: l.id, title: l.title.replace(/^S\d+\s+/i, "") }))}
        milestones={RUNNING_ACTIVITY.milestones.slice(0, 2)}
        range={RUNNING_ACTIVITY.range}
        spans={RUNNING_ACTIVITY.spans
          .filter(s => ["conductor", "s1", "s2"].includes(s.lane))
          .map(s => ({
            ...s,
            label: s.label.replace(/^S\d+\s+/i, "").replace(/\bslices\b/gi, "parts"),
          }))}
      />
    ),
    renderFallback: () => (
      <LaneChart
        axisCaption="3 lanes"
        lanes={RUNNING_ACTIVITY.lanes
          .slice(0, 3)
          .map(l => ({ id: l.id, title: l.title.replace(/^S\d+\s+/i, "") }))}
        range={RUNNING_ACTIVITY.range}
        spans={RUNNING_ACTIVITY.spans
          .filter(s => ["conductor", "s1", "s2"].includes(s.lane))
          .map(s => ({
            ...s,
            label: s.label.replace(/^S\d+\s+/i, "").replace(/\bslices\b/gi, "parts"),
          }))}
      />
    ),
  },
  {
    id: "branch_graph",
    title: "Branch graph",
    description:
      "Visualizes parallel work forking off a base commit and landing back onto a shared branch.",
    kind: "branch_graph",
    componentName: "BranchGraph",
    affectuiSource: "agent-branches-clean.tsx + rewind-branches-clean.tsx",
    fallbackKind: "timeline",
    groups: ["all", "branch-graph"],
    schemaJson: `{
  "kind": "branch_graph",
  "branch": "feat/billing-export",
  "headSha": "e12f94b",
  "commits": [{ "id": "c-s4", "sha": "e12f94b", "title": "HTTP export endpoints" }]
}`,
    renderLive: () => (
      <BranchGraph
        branch="feat/billing-export"
        commits={INTEGRATING_COMMITS.slice(0, 4)}
        headSha="e12f94b"
        title=""
      />
    ),
    renderFallback: () => (
      <SimpleFallbackList
        rows={INTEGRATING_COMMITS.slice(0, 3).map(c => ({
          id: c.id,
          label: c.title,
          value: c.timeLabel ?? c.status,
        }))}
      />
    ),
  },
  {
    id: "conflict_matrix",
    title: "File conflicts",
    description:
      "Highlights overlapping file edits across parallel parts and shows conductor merge status.",
    kind: "conflict_matrix",
    componentName: "ConflictMatrix",
    affectuiSource: "conflict-radar-clean.tsx",
    fallbackKind: "list",
    groups: ["all", "branch-graph"],
    schemaJson: `{
  "kind": "conflict_matrix",
  "columns": [{ "id": "S4", "label": "S4" }, { "id": "S5", "label": "S5" }],
  "files": [{ "path": "internal/billing/export_routes.go", "edits": [{ "columnId": "S4", "lines": [82, 110] }] }]
}`,
    renderLive: () => (
      <ConflictMatrix columns={CONFLICT_COLUMNS} files={CONFLICT_FILES.slice(0, 2)} title="" />
    ),
    renderFallback: () => (
      <SimpleFallbackList
        rows={[
          { id: "cf-1", label: "export_routes.go", value: "Conflict" },
          { id: "cf-2", label: "export_types.go", value: "Clean" },
        ]}
      />
    ),
  },
  {
    id: "findings",
    title: "Reviewer findings",
    description: "Pairs reviewer progress cards with shared-spot agreement and expandable notes.",
    kind: "findings",
    componentName: "FindingsPanel",
    affectuiSource: "agent-consensus-clean.tsx + agent-findings-clean.tsx",
    fallbackKind: "list",
    groups: ["all", "findings"],
    schemaJson: `{
  "kind": "findings",
  "actors": [{ "id": "rev-sec", "name": "Security reviewer", "done": 9, "total": 12 }],
  "findings": [{ "id": "f-004", "severity": "blocker", "location": "export_routes.go:118" }]
}`,
    renderLive: () => (
      <FindingsPanel
        actors={REVIEW_ACTORS_ACTIVE}
        findings={REVIEW_FINDINGS_OPEN.slice(0, 3)}
        title=""
      />
    ),
    renderFallback: () => (
      <SimpleFallbackList
        rows={REVIEW_FINDINGS_OPEN.slice(0, 3).map(f => ({
          id: f.id,
          label: f.title,
          value: f.severity === "blocker" ? "Must fix" : f.severity,
        }))}
      />
    ),
  },
  {
    id: "run_transit",
    title: "Merge readiness",
    description:
      "Shows progress from combined changes to the target branch with one clear status pill.",
    kind: "run_transit",
    componentName: "RunTransit",
    affectuiSource: "run-transit-clean.tsx + decision-pipeline-clean.tsx",
    fallbackKind: "progress",
    groups: ["all", "checks-and-transit"],
    schemaJson: `{
  "kind": "run_transit",
  "from": { "code": "Combined work" },
  "to": { "code": "Pull request #418" },
  "progress": 0.88,
  "status": "failed"
}`,
    renderLive: () => (
      <RunTransit
        badge={DELIVERY_CI_RED.transitBadge}
        from={{ code: DELIVERY_CI_RED.fromCode, label: DELIVERY_CI_RED.fromLabel }}
        progress={DELIVERY_CI_RED.transitProgress}
        status={DELIVERY_CI_RED.transitStatus}
        title=""
        to={{ code: DELIVERY_CI_RED.toCode, label: DELIVERY_CI_RED.toLabel }}
      />
    ),
    renderFallback: () => (
      <StackedProgress
        ariaLabel="Combined work to Pull request #418"
        segments={[
          { label: "Passed", tone: "success", value: 7 },
          { label: "Failed", tone: "destructive", value: 1 },
        ]}
        total={8}
      />
    ),
  },
  {
    id: "checks",
    title: "Automated checks",
    description:
      "Plots automated checks on a shared time axis so slow or failing checks stand out immediately.",
    kind: "checks",
    componentName: "ChecksTrack",
    affectuiSource: "trace-waterfall-clean.tsx + decision-pipeline-clean.tsx",
    fallbackKind: "list",
    groups: ["all", "checks-and-transit"],
    schemaJson: `{
  "kind": "checks",
  "items": [{ "id": "chk-web-type", "label": "Web type check", "status": "failed", "startMs": 24000, "durationMs": 41000 }]
}`,
    renderLive: () => (
      <ChecksTrack
        defaultExpandedId="chk-web-type"
        items={DELIVERY_CI_RED.checks.slice(0, 5)}
        summary="4 of 5 passed · 1 failed"
        title=""
        totalDurationMs={120_000}
      />
    ),
    renderFallback: () => (
      <SimpleFallbackList
        rows={DELIVERY_CI_RED.checks.slice(3, 6).map(c => ({
          id: c.id,
          label: c.label,
          value: c.status,
        }))}
      />
    ),
  },
];
