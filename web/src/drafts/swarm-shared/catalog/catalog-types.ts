/**
 * Discriminated union of v1 block catalog nodes mirroring `_dx.md` §Block catalog (v1).
 * Data interfaces live in `./catalog-data-types.ts` and are re-exported here.
 */
import type { PanelTextSpan } from "../block-model";
import type {
  CatalogAction,
  CatalogAttentionEntry,
  CatalogBannerTone,
  CatalogCompareAsset,
  CatalogFeedItem,
  CatalogFormField,
  CatalogGraphEdge,
  CatalogGraphNode,
  CatalogListGroup,
  CatalogMediaSeries,
  CatalogMetric,
  CatalogProgressSegment,
  CatalogTimelineLane,
  CatalogTimelineMark,
  CatalogTimelineSpan,
  CatalogTone,
} from "./catalog-data-types";

export type {
  CatalogAction,
  CatalogAttentionChoice,
  CatalogAttentionEntry,
  CatalogBannerTone,
  CatalogCompareAsset,
  CatalogFeedItem,
  CatalogFeedItemKind,
  CatalogFeedMedia,
  CatalogFormField,
  CatalogFormFieldOption,
  CatalogGraphEdge,
  CatalogGraphNode,
  CatalogListGroup,
  CatalogListRow,
  CatalogListRowDetail,
  CatalogMediaItem,
  CatalogMediaSeries,
  CatalogMetric,
  CatalogProgressSegment,
  CatalogSessionBinding,
  CatalogSpanTone,
  CatalogTimelineLane,
  CatalogTimelineMark,
  CatalogTimelineSpan,
  CatalogTone,
} from "./catalog-data-types";

export interface CatalogBlockBase {
  id: string;
  fallback?: CatalogBlock;
}

export type CatalogBlock =
  | (CatalogBlockBase & {
      type: "header";
      title: string;
      subtitle?: string;
      density?: "full" | "condensed";
      state: {
        word: string;
        tone: CatalogTone;
        glyph?: "running" | "idle" | "attention" | "failed" | "done" | "stopped";
      };
      metrics: readonly CatalogMetric[];
      actions: readonly CatalogAction[];
      menu: readonly CatalogAction[];
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "tabs";
      defaultTabId?: string;
      tabs: readonly {
        id: string;
        title: string;
        badge?: number;
        blocks: readonly CatalogBlock[];
      }[];
    })
  | (CatalogBlockBase & {
      type: "section";
      title?: string;
      collapsed?: boolean;
      loading?: boolean;
      error?: string;
      blocks: readonly CatalogBlock[];
    })
  | (CatalogBlockBase & {
      type: "banner";
      tone: CatalogBannerTone;
      text: string;
      actions: readonly CatalogAction[];
    })
  | (CatalogBlockBase & {
      type: "split";
      primaryTitle?: string;
      secondaryTitle?: string;
      primary: readonly CatalogBlock[];
      secondary: readonly CatalogBlock[];
    })
  | (CatalogBlockBase & {
      type: "metric_grid";
      columns?: 1 | 2 | 3 | 4;
      metrics: readonly CatalogMetric[];
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "progress";
      segments: readonly CatalogProgressSegment[];
      total: number;
      label: string;
      caption?: string;
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "list";
      groups: readonly CatalogListGroup[];
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "feed";
      window: {
        first: number;
        last: number;
        total: number;
        hasEarlier: boolean;
        loadingEarlier?: boolean;
        earlierError?: string;
      };
      items: readonly CatalogFeedItem[];
      earlierItems?: readonly CatalogFeedItem[];
      unreadFrom?: number;
      filters: readonly string[];
      initialFilter?: string | null;
      search: string;
      initialMarkedNumber?: number | null;
      initialScrolledUp?: boolean;
      initialNewBelow?: number;
      composer?: {
        placeholder: string;
        mentions: readonly string[];
        submit: { action: string; field: string };
      };
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "timeline";
      lanes: readonly CatalogTimelineLane[];
      spans: readonly CatalogTimelineSpan[];
      marks: readonly CatalogTimelineMark[];
      range: { from: string; to: string };
      replay: boolean;
      initialPosition?: "start" | "mid" | "live";
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "graph";
      nodes: readonly CatalogGraphNode[];
      edges: readonly CatalogGraphEdge[];
      compactNodes?: readonly CatalogGraphNode[];
      compactEdges?: readonly CatalogGraphEdge[];
      replay: boolean;
      tableLabel: string;
      initialMode?: "small" | "compact" | "table";
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "media_strip";
      series: readonly CatalogMediaSeries[];
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "compare";
      before: CatalogCompareAsset;
      after: CatalogCompareAsset;
      initialPosition?: number;
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & { type: "text"; spans: readonly PanelTextSpan[] })
  | (CatalogBlockBase & {
      type: "form";
      fields: readonly CatalogFormField[];
      submit: { action: CatalogAction };
      submitting?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "action";
      action: CatalogAction;
      description?: string;
      defaultConfirmOpen?: boolean;
    })
  | (CatalogBlockBase & {
      type: "menu";
      label: string;
      items: readonly CatalogAction[];
    })
  | (CatalogBlockBase & {
      type: "composer";
      placeholder: string;
      mentions: readonly string[];
      submit: { action: string; field: string };
      disabled?: boolean;
      disabledNote?: string;
    })
  | (CatalogBlockBase & {
      type: "attention";
      sessions: readonly string[];
      items: readonly CatalogAttentionEntry[];
      loading?: boolean;
      error?: string;
    })
  | (CatalogBlockBase & {
      type: "empty";
      text: string;
      hint?: string;
      action?: CatalogAction;
    })
  | (CatalogBlockBase & {
      type: "unsupported";
      unknownType: string;
      reason?: string;
    });
