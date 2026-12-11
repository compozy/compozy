/**
 * Pure data shapes shared by the v1 block catalog renderers.
 * Re-exported from `./catalog-types.ts`.
 */
import type { PermissionRequest } from "@/systems/session/types";

import type { PanelActionSpec, PanelTextSpan } from "../block-model";

export type CatalogTone = "neutral" | "attn" | "destructive";
export type CatalogBannerTone = "neutral" | "attention" | "danger";
export type CatalogSpanTone = "running" | "waiting" | "done" | "attention" | "failed";

export interface CatalogAction extends PanelActionSpec {
  /** Optional error shown inline at the action after a failed call (US-030 AC-4). */
  error?: string;
}

export interface CatalogMetric {
  id: string;
  label: string;
  value: string;
  numericValue?: number;
  suffix?: string;
  hint?: string;
  tone?: "default" | "brand" | "success" | "warning" | "destructive";
}

export interface CatalogProgressSegment {
  id: string;
  value: number;
  tone: CatalogTone;
  label: string;
}

export type CatalogSessionBinding =
  | {
      kind: "live";
      sessionId: string;
      glyph:
        | "running"
        | "idle"
        | "delegated"
        | "attention"
        | "failed"
        | "queued"
        | "done"
        | "stopped";
      stateWord: string;
      runtime: string;
      branch?: string;
      updatedAt: string;
    }
  | {
      kind: "deleted";
      sessionId: string;
    }
  | {
      kind: "restricted";
      sessionId: string;
    };

export interface CatalogListRowDetail {
  summary: string;
  fields: readonly { label: string; value: string; mono?: boolean }[];
  actions?: readonly CatalogAction[];
}

export interface CatalogListRow {
  id: string;
  title: string;
  subtitle?: string;
  tags: readonly string[];
  sessionId?: string;
  sessionBinding?: CatalogSessionBinding;
  secondaryState?: string;
  children?: readonly CatalogListRow[];
  actions: readonly CatalogAction[];
  detail?: CatalogListRowDetail;
  defaultDetailOpen?: boolean;
}

export interface CatalogListGroup {
  id: string;
  title: string;
  count: number;
  collapsed: boolean;
  hideHeader?: boolean;
  loading?: boolean;
  error?: string;
  rows: readonly CatalogListRow[];
}

export interface CatalogFeedMedia {
  id: string;
  asset: string;
  caption: string;
  width: number;
  height: number;
}

export type CatalogFeedItemKind = "note" | "done" | "blocked" | "error" | "system";

export interface CatalogFeedItem {
  key: string;
  number?: number;
  author: string;
  kind?: CatalogFeedItemKind;
  time: string;
  spans: readonly PanelTextSpan[];
  markdown?: string;
  media: readonly CatalogFeedMedia[];
  replyTo?: number;
}

export interface CatalogTimelineLane {
  id: string;
  title: string;
  subtitle?: string;
  sessionId?: string;
}

export interface CatalogTimelineSpan {
  id: string;
  lane: string;
  from: string;
  to: string;
  tone: CatalogSpanTone;
  label?: string;
  note?: string;
}

export interface CatalogTimelineMark {
  id: string;
  lane: string;
  at: string;
  ref?: number;
  label: string;
  kind?: "event" | "handoff" | "attention" | "failed";
}

export interface CatalogGraphNode {
  id: string;
  title: string;
  subtitle?: string;
  sessionId?: string;
  state?: "running" | "idle" | "attention" | "failed" | "done";
}

export interface CatalogGraphEdge {
  id: string;
  from: string;
  to: string;
  weight: number;
  label?: string;
  notes?: readonly string[];
}

export interface CatalogMediaItem {
  id: string;
  asset: string;
  caption: string;
  meta: string;
  takenAt?: string;
  width?: number;
  height?: number;
  ref?: number;
  failed?: boolean;
  loading?: boolean;
  retryAsset?: string;
}

export interface CatalogMediaSeries {
  id: string;
  title: string;
  items: readonly CatalogMediaItem[];
}

export interface CatalogCompareAsset {
  asset: string;
  caption: string;
  width?: number;
  height?: number;
}

export interface CatalogFormFieldOption {
  value: string;
  label: string;
}

export interface CatalogFormField {
  name: string;
  label: string;
  kind: "text" | "number" | "select" | "toggle" | "runtime";
  value: unknown;
  hint?: string;
  placeholder?: string;
  required?: boolean;
  error?: string;
  min?: number;
  max?: number;
  step?: number;
  unit?: string;
  options?: readonly CatalogFormFieldOption[];
}

export interface CatalogAttentionChoice {
  id: string;
  title: string;
  summary?: string;
  recommended?: boolean;
}

export type CatalogAttentionEntry =
  | {
      id: string;
      kind: "question";
      sessionId: string;
      sourceName: string;
      title: string;
      detail: string;
      since: string;
      choices: readonly CatalogAttentionChoice[];
      allowOwnWords?: boolean;
      status: "open" | "sending" | "answered" | "failed";
      answerText?: string;
      errorCause?: string;
    }
  | {
      id: string;
      kind: "approval";
      sessionId: string;
      sourceName: string;
      since: string;
      permission: PermissionRequest;
      subject?: string | null;
      status: "open" | "sending" | "answered" | "failed";
      answerText?: string;
      errorCause?: string;
    }
  | {
      id: string;
      kind: "program";
      title: string;
      text: string;
      since: string;
      actions: readonly CatalogAction[];
      status: "open" | "sending" | "answered" | "failed";
      answerText?: string;
      errorCause?: string;
    };
