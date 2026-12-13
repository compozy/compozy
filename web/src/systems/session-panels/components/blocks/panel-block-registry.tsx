import type { ComponentType } from "react";

import type { PanelBlock } from "../../types";
import { ActionBlock, MenuBlock } from "./action-blocks";
import { AttentionBlock } from "./attention-block";
import { CompareBlock } from "./compare-block";
import { ComposerBlock } from "./composer-block";
import { DagBlock } from "./dag-block-lazy";
import { EmptyBlock, MetricGridBlock, ProgressBlock } from "./data-blocks";
import { FeedBlock } from "./feed-block";
import { FormBlock } from "./form-block";
import { GraphBlock } from "./graph-block-lazy";
import { HeaderBlock } from "./header-block";
import { ListBlock } from "./list-block";
import { BannerBlock, SplitBlock, TabsBlock } from "./layout-blocks";
import { MediaStripBlock } from "./media-strip-block";
import { SectionBlock } from "./section-block";
import { TextBlock } from "./text-block";
import { LanesBlock, TimelineBlock } from "./timeline-block";
import {
  ActivityLogBlock,
  BranchGraphBlock,
  ChecksBlock,
  ConflictMatrixBlock,
  FindingsBlock,
} from "./viz-history-blocks";
import {
  BudgetMeterBlock,
  CriticalPathBlock,
  RunTransitBlock,
  StageTrackBlock,
} from "./viz-progress-blocks";

export type PanelBlockRenderer = ComponentType<{ block: PanelBlock }>;

/**
 * The one block registry of the panel host (ADR-006). A type that is not here renders its
 * `fallback` or the unsupported placeholder. The host advertises exactly these keys on open,
 * so a program can send fallbacks for the rest.
 */
export const PANEL_BLOCK_RENDERERS: Readonly<Record<string, PanelBlockRenderer>> = {
  header: HeaderBlock,
  tabs: TabsBlock,
  section: SectionBlock,
  banner: BannerBlock,
  split: SplitBlock,
  metric_grid: MetricGridBlock,
  progress: ProgressBlock,
  text: TextBlock,
  empty: EmptyBlock,
  action: ActionBlock,
  menu: MenuBlock,
  form: FormBlock,
  composer: ComposerBlock,
  list: ListBlock,
  attention: AttentionBlock,
  feed: FeedBlock,
  timeline: TimelineBlock,
  graph: GraphBlock,
  media_strip: MediaStripBlock,
  compare: CompareBlock,
  // Rich visualizations (`_uiux.md` S5). Each carries a required fallback to a kind above.
  stage_track: StageTrackBlock,
  critical_path: CriticalPathBlock,
  budget_meter: BudgetMeterBlock,
  dag: DagBlock,
  activity_log: ActivityLogBlock,
  lanes: LanesBlock,
  branch_graph: BranchGraphBlock,
  conflict_matrix: ConflictMatrixBlock,
  findings: FindingsBlock,
  checks: ChecksBlock,
  run_transit: RunTransitBlock,
};

export const SUPPORTED_PANEL_BLOCKS: readonly string[] = Object.keys(PANEL_BLOCK_RENDERERS);

/**
 * The block the host draws for `block`: the block itself when its type has a renderer, else the
 * first fallback in its chain that has one, else null (the placeholder).
 */
export function resolvePanelBlock(
  block: PanelBlock,
  renderers: Readonly<Record<string, PanelBlockRenderer>> = PANEL_BLOCK_RENDERERS
): { block: PanelBlock; Renderer: PanelBlockRenderer } | null {
  let candidate: PanelBlock | undefined = block;
  for (let depth = 0; candidate && depth < 8; depth += 1) {
    const Renderer = renderers[candidate.type ?? ""];
    if (Renderer) return { block: candidate, Renderer };
    candidate = candidate.fallback;
  }
  return null;
}
