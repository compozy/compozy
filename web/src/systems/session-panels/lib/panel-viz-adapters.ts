import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
// Pure adapters from the visualization block kinds (`_uiux.md` S5) to the `@compozy/ui`
// component props. Renderers add only React-owned pieces (avatars, links) on top. Wire fields are
// snake_case and times are Unix milliseconds; the components read camelCase and ISO 8601.

import type {
  ActivityLogEntry,
  BranchGraphCommit,
  CheckTrackItem,
  ConflictMatrixColumn,
  ConflictMatrixFile,
  CriticalPathLane,
  CriticalPathSpan,
  FindingRecord,
  FindingsActor,
  LaneChartArc,
  LaneChartMilestone,
  RunTransitProps,
  StageTrackLoop,
  StageTrackStage,
  TickMeterSegment,
} from "@compozy/ui";

import type { PanelBlock, PanelFileEdit, PanelFileEdits, PanelLink } from "../types";
import { panelSafeHref } from "./panel-format";
import {
  activityStatus,
  actorStatus,
  arcKind,
  checkStatus,
  columnStatus,
  commitStatus,
  findingDisposition,
  findingSeverity,
  spanStatus,
  stageStatus,
  tickTone,
  transitStatus,
} from "./panel-viz-status";

/** Omits `undefined` and empty-string values, so optional props stay absent. */
function defined<T extends object>(value: T): T {
  const out = {} as T;
  for (const [key, entry] of Object.entries(value)) {
    if (entry !== undefined && entry !== null && entry !== "") {
      (out as Record<string, unknown>)[key] = entry;
    }
  }
  return out;
}

function finite(value: number | null | undefined): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

/** Unix milliseconds as ISO 8601, or null when the value is not a time. */
export function panelIsoAt(ms: number | null | undefined): string | null {
  const value = finite(ms);
  if (value === undefined) return null;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date.toISOString();
}

/** A wall-clock label (`13:08`) for Unix milliseconds. */
export function panelClockLabel(ms: number | null | undefined, locale: Locale): string | undefined {
  const value = finite(ms);
  if (value === undefined) return undefined;
  return new Date(value).toLocaleTimeString(locale, {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}

const compactFormat = (locale: string) =>
  new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 2 });
const compactByLocale = { en: compactFormat("en"), "pt-BR": compactFormat("pt-BR") };
const usdBR = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "USD" });
const MONEY_UNITS = new Set(["usd", "$", "dollars"]);

/** A meter value in its unit: `$13.80` for money, `1.14M` or `840k` for counts. */
export function formatBudgetValue(
  value: number,
  unit: string | undefined,
  locale: Locale = getLocale()
): string {
  const amount = Number.isFinite(value) ? value : 0;
  if (MONEY_UNITS.has((unit ?? "").trim().toLowerCase()))
    return locale === "pt-BR" ? usdBR.format(amount) : `$${amount.toFixed(2)}`;
  return compactByLocale[locale].format(amount).replace("K", "k");
}

/**
 * A wire link the panel may follow: a same-origin path navigates in the app, an HTTPS URL opens
 * outside it. Anything else is dropped.
 */
export function panelVizLink(link: PanelLink | null | undefined): RunTransitProps["link"] {
  if (!link?.label) return undefined;
  const safe = panelSafeHref(link.url);
  if (!safe) return undefined;
  return safe.external
    ? { label: link.label, href: safe.href, external: true }
    : { label: link.label, href: safe.href };
}

export function stageTrackModel(block: PanelBlock): {
  stages: StageTrackStage[];
  loops: StageTrackLoop[];
} {
  const stages = (block.stages ?? []).map(stage =>
    defined<StageTrackStage>({
      id: stage.id,
      label: stage.label,
      status: stageStatus(stage.status),
      meta: stage.meta,
      detail: stage.detail,
      duration: stage.duration,
      progress: finite(stage.progress),
    })
  );
  const known = new Set(stages.map(stage => stage.id));
  const loops: StageTrackLoop[] = [];
  for (const loop of block.loops ?? []) {
    if (!known.has(loop.from) || !known.has(loop.to) || loop.count <= 0) continue;
    loops.push(
      defined<StageTrackLoop>({
        id: loop.id,
        from: loop.from,
        to: loop.to,
        count: loop.count,
        label: loop.label,
        reasons: loop.reasons?.length ? loop.reasons : undefined,
        failed: loop.failed || undefined,
      })
    );
  }
  return { stages, loops };
}

export function criticalPathModel(block: PanelBlock): {
  lanes: CriticalPathLane[];
  spans: CriticalPathSpan[];
  criticalOnly: boolean;
} {
  const lanes = (block.lanes ?? []).map(lane => ({ id: lane.id, label: lane.title }));
  const known = new Set(lanes.map(lane => lane.id));
  const spans: CriticalPathSpan[] = [];
  for (const span of block.spans ?? []) {
    const label = span.label ?? span.text;
    if (!span.id || !span.lane || !label || !known.has(span.lane)) continue;
    spans.push(
      defined<CriticalPathSpan>({
        id: span.id,
        label,
        code: span.ref,
        shortLabel: span.short_label,
        lane: span.lane,
        status: spanStatus(span.status),
        durationMs: finite(span.duration_ms),
        deps: span.deps?.length ? span.deps : undefined,
        ownerName: span.owner,
        detail: span.detail,
        rounds: finite(span.rounds),
      })
    );
  }
  return { lanes, spans, criticalOnly: block.critical_only === true };
}

export interface BudgetMeterModel {
  segments: TickMeterSegment[];
  totalLabel: string;
  limit?: number;
  limitLabel?: string;
  complete: boolean;
  missingSources?: string[];
  live: boolean;
}

/** Segment id of the usage the breakdown does not name. */
const BUDGET_OTHER_SEGMENT_ID = "budget-other";

/** `base`, or `base-2`, `base-3`… when a supplied segment already uses it. */
function unusedSegmentId(segments: readonly TickMeterSegment[], base: string): string {
  const used = new Set(segments.map(segment => segment.id));
  let id = base;
  for (let n = 2; used.has(id); n += 1) id = `${base}-${n}`;
  return id;
}

/**
 * A complete block can report a `total` above its breakdown. The meter then draws the remainder
 * as a neutral "Other" part, so the bar and its label show the same total.
 */
function withBudgetRemainder(
  segments: TickMeterSegment[],
  total: number | undefined,
  unit: string | undefined,
  locale: Locale
): TickMeterSegment[] {
  if (total === undefined || total <= 0) return segments;
  const parts = segments.reduce((sum, segment) => sum + segment.value, 0);
  const remainder = total - parts;
  if (remainder <= total * 1e-9) return segments;
  return [
    ...segments,
    {
      id: unusedSegmentId(segments, BUDGET_OTHER_SEGMENT_ID),
      label: m.panels_other({}, { locale }),
      value: remainder,
      formatted: formatBudgetValue(remainder, unit, locale),
      tone: "soft",
    },
  ];
}

export function budgetMeterModel(
  block: PanelBlock,
  locale: Locale = getLocale()
): BudgetMeterModel {
  const unit = block.unit;
  const limit = finite(block.limit);
  const complete = block.complete !== false;
  const parts = (block.segments ?? []).map((segment, index) =>
    defined<TickMeterSegment>({
      id: segment.id ?? `${segment.label}-${index}`,
      label: segment.label,
      value: Math.max(0, finite(segment.value) ?? 0),
      formatted: segment.formatted || formatBudgetValue(segment.value, unit, locale),
      secondary: segment.secondary,
      tone: tickTone(segment.tone),
    })
  );
  return defined<BudgetMeterModel>({
    segments: complete ? withBudgetRemainder(parts, finite(block.total), unit, locale) : parts,
    totalLabel: block.formatted_total || formatBudgetValue(block.total ?? 0, unit, locale),
    limit,
    limitLabel:
      limit === undefined
        ? undefined
        : block.formatted_limit || formatBudgetValue(limit, unit, locale),
    complete,
    missingSources: block.missing_sources?.length ? block.missing_sources : undefined,
    live: block.live === true,
  });
}

export function activityLogModel(block: PanelBlock, locale: Locale): ActivityLogEntry[] {
  return (block.entries ?? []).map(entry =>
    defined<ActivityLogEntry>({
      id: entry.id,
      actor: entry.actor,
      action: entry.action,
      subject: entry.subject,
      after: entry.after,
      quote: entry.quote,
      timeLabel: entry.time_label || panelClockLabel(entry.at, locale),
      status: activityStatus(entry.status),
      thread: entry.thread,
      merges: entry.merges?.length ? entry.merges : undefined,
      detail: entry.detail,
    })
  );
}

export function laneArcsModel(block: PanelBlock): LaneChartArc[] {
  const lanes = new Set((block.lanes ?? []).map(lane => lane.id));
  const out: LaneChartArc[] = [];
  for (const arc of block.arcs ?? []) {
    const at = panelIsoAt(arc.at);
    if (!at || !lanes.has(arc.from_lane) || !lanes.has(arc.to_lane)) continue;
    out.push(
      defined<LaneChartArc>({
        id: arc.id,
        fromLane: arc.from_lane,
        toLane: arc.to_lane,
        at,
        kind: arcKind(arc.kind),
        label: arc.label,
        detail: arc.detail,
      })
    );
  }
  return out;
}

export function laneMilestonesModel(block: PanelBlock): LaneChartMilestone[] {
  const lanes = new Set((block.lanes ?? []).map(lane => lane.id));
  const out: LaneChartMilestone[] = [];
  for (const milestone of block.milestones ?? []) {
    const at = panelIsoAt(milestone.at);
    if (!at || !lanes.has(milestone.lane)) continue;
    out.push(
      defined<LaneChartMilestone>({
        id: milestone.id,
        lane: milestone.lane,
        at,
        label: milestone.label,
        code: milestone.code,
      })
    );
  }
  return out;
}

/** A full commit hash in the short form the branch graph shows (`e12f94b`); other text as given. */
export function shortCommitSha(sha: string | undefined): string | undefined {
  if (!sha) return undefined;
  return /^[0-9a-f]{8,64}$/i.test(sha) ? sha.slice(0, 7) : sha;
}

export function branchGraphModel(
  block: PanelBlock,
  locale: Locale = getLocale()
): {
  branch: string;
  headSha?: string;
  commits: BranchGraphCommit[];
} {
  const commits = (block.commits ?? []).map(commit =>
    defined<BranchGraphCommit>({
      id: commit.id,
      sha: shortCommitSha(commit.sha),
      sourceSha: shortCommitSha(commit.source_sha),
      baseCommitId: commit.base_commit_id,
      conflictsWithId: commit.conflicts_with_id,
      tag: commit.tag,
      trailer: commit.trailer,
      sourceBranch: commit.source_branch,
      title: commit.title,
      author: commit.author,
      status: commitStatus(commit.status),
      timeLabel: commit.time_label || panelClockLabel(commit.at, locale),
      files: finite(commit.files),
      added: finite(commit.added),
      removed: finite(commit.removed),
      conflictCount: finite(commit.conflict_count),
      conflictSummary: commit.conflict_summary,
      detail: commit.body,
    })
  );
  return defined({ branch: block.branch ?? "", headSha: shortCommitSha(block.head), commits });
}

function fileEdits(
  edits: readonly PanelFileEdit[],
  known: ReadonlySet<string>
): ConflictMatrixFile["edits"] {
  const out: ConflictMatrixFile["edits"][number][] = [];
  for (const edit of edits) {
    if (!known.has(edit.column_id)) continue;
    out.push(
      defined({
        columnId: edit.column_id,
        lines: [edit.lines.from, edit.lines.to] as const,
        summary: edit.summary,
      })
    );
  }
  return out;
}

export function conflictMatrixModel(block: PanelBlock): {
  columns: ConflictMatrixColumn[];
  files: ConflictMatrixFile[];
} {
  const columns = (block.columns ?? []).map(column =>
    defined<ConflictMatrixColumn>({
      id: column.id,
      label: column.title,
      subtitle: column.subtitle,
      status: columnStatus(column.status),
    })
  );
  const known = new Set(columns.map(column => column.id));
  const files = (block.files ?? []).map((file: PanelFileEdits) =>
    defined<ConflictMatrixFile>({
      path: file.path,
      edits: fileEdits(file.edits, known),
      resolvedBy: file.resolved_by,
      recorded: file.recorded === true ? true : undefined,
    })
  );
  return { columns, files };
}

export function findingsModel(block: PanelBlock): {
  actors: FindingsActor[];
  findings: FindingRecord[];
} {
  const actors = (block.actors ?? []).map(actor =>
    defined<FindingsActor>({
      id: actor.id,
      name: actor.name,
      role: actor.role,
      step: actor.step,
      done: Math.max(0, actor.done),
      total: Math.max(0, actor.total),
      status: actorStatus(actor.status),
    })
  );
  const findings = (block.findings ?? []).map(finding =>
    defined<FindingRecord>({
      id: finding.id,
      actorId: finding.actor_id,
      severity: findingSeverity(finding.severity),
      disposition: findingDisposition(finding.disposition),
      title: finding.title,
      summary: finding.summary,
      repairStatus: finding.repair_status,
      location: finding.location,
      overlapKey: finding.overlap_key,
      evidence: finding.evidence,
      reference: finding.ref,
      timeLabel: finding.time_label,
    })
  );
  return { actors, findings };
}

export function checksModel(block: PanelBlock): {
  items: CheckTrackItem[];
  totalDurationMs?: number;
} {
  const items: CheckTrackItem[] = [];
  (block.items ?? []).forEach((item, index) => {
    const label = item.label ?? item.text;
    if (!label) return;
    items.push(
      defined<CheckTrackItem>({
        id: item.id ?? item.key ?? `check-${index}`,
        label,
        status: checkStatus(item.status),
        startMs: finite(item.start_ms),
        durationMs: finite(item.duration_ms),
        duration: item.duration,
        detail: item.detail,
        repairNote: item.repair_note,
        excerpt: item.excerpt,
      })
    );
  });
  return defined({ items, totalDurationMs: finite(block.total_duration_ms) });
}

export function runTransitModel(
  block: PanelBlock
): Pick<RunTransitProps, "from" | "to" | "progress" | "status" | "badge" | "meta" | "link"> {
  return defined({
    from: defined({ code: block.from?.code ?? "", label: block.from?.label }),
    to: defined({ code: block.to?.code ?? "", label: block.to?.label }),
    progress: Math.max(0, Math.min(1, finite(block.progress) ?? 0)),
    status: transitStatus(block.status),
    badge: block.badge,
    meta: block.meta,
    link: panelVizLink(block.link),
  });
}
