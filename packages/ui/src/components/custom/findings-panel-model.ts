import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_controls";
import type { ReactNode } from "react";

export type FindingSeverity = "blocker" | "nit" | "deferred";
export type FindingDisposition = "open" | "sent_back" | "fixed" | "verified";
export type FindingsActorStatus = "running" | "done" | "failed";

export interface FindingsActor {
  id: string;
  name: string;
  role?: string;
  avatar?: ReactNode;
  /** Plain line about the current step while the actor runs. */
  step?: string;
  done: number;
  total: number;
  status: FindingsActorStatus;
}

export interface FindingRecord {
  id: string;
  actorId: string;
  severity: FindingSeverity;
  disposition: FindingDisposition;
  /** Plain-language title shown on the collapsed finding row. */
  title: string;
  /** Plain-language explanation shown first when expanded. */
  summary?: string;
  /** Optional read-only line about automatic repair progress. */
  repairStatus?: string;
  /** File and line span (shown inside collapsed `Technical details`). */
  location?: string;
  /** Normalized key shared when several actors flag the same spot. Defaults to `location`. */
  overlapKey?: string;
  /** Technical evidence (shown inside collapsed `Technical details`). */
  evidence?: string;
  /** Requirement or document reference (shown inside collapsed `Technical details`). */
  reference?: string;
  timeLabel?: string;
}

export type FindingsSeverityFilter = "all" | FindingSeverity;

export interface FindingsFilter {
  actorId: string | null;
  severity: FindingsSeverityFilter;
  agreedOnly: boolean;
}

export interface FindingsSummary {
  /** Distinct actors per agreement key. */
  actorsByKey: ReadonlyMap<string, ReadonlySet<string>>;
  /** Keys flagged by more than one actor. */
  sharedKeys: ReadonlySet<string>;
  /** Open blockers per actor id. */
  openBlockersByActor: ReadonlyMap<string, number>;
}

export function findingAgreementKey(finding: FindingRecord): string | undefined {
  return finding.overlapKey ?? finding.location;
}

/** One pass over the findings: agreement per key and open blockers per actor. */
export function summarizeFindings(findings: readonly FindingRecord[]): FindingsSummary {
  const actorsByKey = new Map<string, Set<string>>();
  const openBlockersByActor = new Map<string, number>();
  const sharedKeys = new Set<string>();

  for (const finding of findings) {
    if (finding.severity === "blocker" && finding.disposition === "open") {
      openBlockersByActor.set(finding.actorId, (openBlockersByActor.get(finding.actorId) ?? 0) + 1);
    }
    const key = findingAgreementKey(finding);
    if (!key) continue;
    const actors = actorsByKey.get(key) ?? new Set<string>();
    actors.add(finding.actorId);
    actorsByKey.set(key, actors);
    if (actors.size > 1) sharedKeys.add(key);
  }

  return { actorsByKey, sharedKeys, openBlockersByActor };
}

/** Number of distinct actors who flagged the same spot as `finding` (at least 1). */
export function agreementCount(finding: FindingRecord, summary: FindingsSummary): number {
  const key = findingAgreementKey(finding);
  return key ? (summary.actorsByKey.get(key)?.size ?? 1) : 1;
}

/** Plain agreement label: two actors read "Both agree", more read "3 agree". */
export function agreementLabel(count: number, locale = getLocale()): string {
  return count > 2
    ? m.ui_controls_agree({ count: count.toLocaleString(locale) }, { locale })
    : m.ui_controls_both_agree({}, { locale });
}

export function filterFindings(
  findings: readonly FindingRecord[],
  filter: FindingsFilter,
  summary: FindingsSummary
): FindingRecord[] {
  return findings.filter(finding => {
    if (filter.actorId && finding.actorId !== filter.actorId) return false;
    if (filter.severity !== "all" && finding.severity !== filter.severity) return false;
    if (!filter.agreedOnly) return true;
    const key = findingAgreementKey(finding);
    return key !== undefined && summary.sharedKeys.has(key);
  });
}

/** The first open blocker is the one row that carries the red glyph. */
export function firstOpenBlockerId(findings: readonly FindingRecord[]): string | null {
  return findings.find(f => f.severity === "blocker" && f.disposition === "open")?.id ?? null;
}
