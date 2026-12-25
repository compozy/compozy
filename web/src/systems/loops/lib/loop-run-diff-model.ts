import { getLocale } from "@compozy/i18n";
import {
  isLoopDiffChange,
  LOOP_DIFF_CHANGE_LABEL,
  LOOP_DIFF_CHANGES,
  type LoopDiffChange,
} from "./loop-request-vocabulary";
import { isTerminalLoopStatus } from "./loop-formatters";
import type { LoopDiff, LoopDiffInput, LoopDiffNode, LoopDiffValue } from "../types";

export interface LoopDiffValueView {
  text: string;

  summary: string;
  isSummarized: boolean;
  isAbsent: boolean;
}

export interface LoopDiffRowView {
  key: string;
  nodeId: string;
  itemIndex: number | null;
  change: LoopDiffChange;

  cause: string;
  base: LoopDiffValueView;
  against: LoopDiffValueView;
}

export interface LoopDiffGroupView {
  change: LoopDiffChange;
  label: string;
  rows: LoopDiffRowView[];
}

export interface LoopDiffInputRowView {
  key: string;
  base: LoopDiffValueView;
  against: LoopDiffValueView;
  changed: boolean;
}

export interface LoopDiffView {
  kind: string;
  isRunCompare: boolean;
  groups: LoopDiffGroupView[];
  inputs: LoopDiffInputRowView[];

  isEmpty: boolean;

  hasDefinitionDivergence: boolean;

  liveSide: "base" | "against" | null;
  terminalBase: string;
  terminalAgainst: string;
}

function formatBytes(size: number, locale = getLocale()): string {
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024)
    return `${(size / 1024).toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false })} KB`;
  return `${(size / (1024 * 1024)).toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false })} MB`;
}

function formatInline(value: unknown): string {
  if (typeof value === "string") return value;
  if (value === undefined) return "";
  return JSON.stringify(value);
}

function projectValue(value: LoopDiffValue | undefined, locale = getLocale()): LoopDiffValueView {
  if (!value) {
    return { text: "", summary: "", isSummarized: false, isAbsent: true };
  }
  if (value.inline !== undefined) {
    return {
      text: formatInline(value.inline),
      summary: "",
      isSummarized: false,
      isAbsent: false,
    };
  }
  const parts: string[] = [];
  if (value.size !== undefined) parts.push(formatBytes(value.size, locale));
  if (value.hash) parts.push(value.hash);
  return {
    text: "",
    summary: parts.join(" · "),
    isSummarized: parts.length > 0,
    isAbsent: parts.length === 0,
  };
}

function projectRow(node: LoopDiffNode, index: number, locale = getLocale()): LoopDiffRowView {
  const change: LoopDiffChange = isLoopDiffChange(node.change) ? node.change : "changed";
  return {
    key: `${node.node_id}:${node.item_index ?? "x"}:${index}`,
    nodeId: node.node_id,
    itemIndex: node.item_index ?? null,
    change,
    cause: node.cause ?? "",
    base: projectValue(node.base, locale),
    against: projectValue(node.against, locale),
  };
}

function projectInput(input: LoopDiffInput, locale = getLocale()): LoopDiffInputRowView {
  const base = projectValue(input.base, locale);
  const against = projectValue(input.against, locale);
  return {
    key: input.key,
    base,
    against,
    changed: base.text !== against.text || base.summary !== against.summary,
  };
}

export function projectLoopDiff(diff: LoopDiff, locale = getLocale()): LoopDiffView {
  const rows = diff.nodes.map((item, index) => projectRow(item, index, locale));

  const byChange = new Map<LoopDiffChange, LoopDiffRowView[]>();
  for (const row of rows) {
    const bucket = byChange.get(row.change);
    if (bucket) bucket.push(row);
    else byChange.set(row.change, [row]);
  }
  const groups: LoopDiffGroupView[] = [];
  for (const change of LOOP_DIFF_CHANGES) {
    const grouped = byChange.get(change);
    if (!grouped || grouped.length === 0) continue;
    groups.push({
      change,
      label: LOOP_DIFF_CHANGE_LABEL(locale)[change],
      rows: grouped,
    });
  }
  const inputs = diff.inputs.map(input => projectInput(input, locale));
  const baseLive = !isTerminalLoopStatus(diff.base.status);
  const againstLive = !isTerminalLoopStatus(diff.against.status);
  return {
    kind: diff.kind,
    isRunCompare: diff.kind === "run",
    groups,
    inputs,
    isEmpty: rows.length === 0 && inputs.every(input => !input.changed),
    hasDefinitionDivergence: diff.definition_divergence === true,
    liveSide: baseLive ? "base" : againstLive ? "against" : null,
    terminalBase: diff.terminal?.base ?? diff.base.status,
    terminalAgainst: diff.terminal?.against ?? diff.against.status,
  };
}

export function comparableGenerations(generations: readonly { generation: number }[]): number[] {
  return [...new Set(generations.map(entry => entry.generation))].sort((a, b) => b - a);
}
