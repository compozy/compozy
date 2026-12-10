/**
 * v1 Block catalog shapes mirroring `.compozy/tasks/swarm/_dx.md` §Block catalog (v1).
 * Shared by the host and block-catalog lanes; re-exported as types from `./model`.
 */
import type {
  SwarmAttentionItem,
  SwarmCaptureRef,
  SwarmLaneMark,
  SwarmLaneSpan,
  SwarmMentionEdge,
  SwarmMessageKind,
  SwarmSignalTone,
} from "./model";

export interface PanelBlockBase {
  id: string;
  fallback?: PanelBlock;
}

export interface PanelActionSpec {
  id: string;
  label: string;
  tool: string;
  input: Record<string, unknown>;
  fields?: readonly string[];
  confirm?: { title: string; body: string; actionLabel: string };
  tone?: "default" | "primary" | "destructive";
  disabledReason?: string;
  inFlight?: boolean;
}

export interface PanelTextSpan {
  kind: "text" | "mention" | "cite" | "session" | "code" | "link";
  value: string;
  ref?: string | number;
}

export type PanelBlock =
  | (PanelBlockBase & {
      type: "header";
      title: string;
      subtitle?: string;
      state: { word: string; tone: SwarmSignalTone };
      metrics: readonly { label: string; value: string; hint?: string }[];
      actions: readonly PanelActionSpec[];
      menu: readonly PanelActionSpec[];
    })
  | (PanelBlockBase & {
      type: "tabs";
      tabs: readonly { id: string; title: string; badge?: number; blocks: readonly PanelBlock[] }[];
    })
  | (PanelBlockBase & {
      type: "section";
      title?: string;
      collapsed?: boolean;
      blocks: readonly PanelBlock[];
    })
  | (PanelBlockBase & {
      type: "banner";
      tone: "neutral" | "attention" | "danger";
      text: string;
      actions: readonly PanelActionSpec[];
    })
  | (PanelBlockBase & {
      type: "split";
      primary: readonly PanelBlock[];
      secondary: readonly PanelBlock[];
    })
  | (PanelBlockBase & {
      type: "metric_grid";
      metrics: readonly { label: string; value: string; hint?: string }[];
    })
  | (PanelBlockBase & {
      type: "progress";
      segments: readonly { value: number; tone: SwarmSignalTone; label: string }[];
      total: number;
      label: string;
    })
  | (PanelBlockBase & {
      type: "list";
      groups: readonly {
        title: string;
        count: number;
        collapsed: boolean;
        rows: readonly {
          id: string;
          title: string;
          subtitle?: string;
          tags: readonly string[];
          sessionId?: string;
          secondaryState?: string;
          actions: readonly PanelActionSpec[];
        }[];
      }[];
    })
  | (PanelBlockBase & {
      type: "feed";
      window: { first: number; last: number; total: number; hasEarlier: boolean };
      items: readonly {
        key: string;
        number?: number;
        author: string;
        kind?: SwarmMessageKind;
        time: string;
        spans: readonly PanelTextSpan[];
        media: readonly SwarmCaptureRef[];
      }[];
      unreadFrom?: number;
      filters: readonly string[];
      search: string;
    })
  | (PanelBlockBase & {
      type: "timeline";
      lanes: readonly { id: string; title: string; sessionId?: string }[];
      spans: readonly SwarmLaneSpan[];
      marks: readonly SwarmLaneMark[];
      range: { from: string; to: string };
      replay: boolean;
    })
  | (PanelBlockBase & {
      type: "graph";
      nodes: readonly { id: string; title: string; sessionId?: string }[];
      edges: readonly SwarmMentionEdge[];
      replay: boolean;
      tableLabel: string;
    })
  | (PanelBlockBase & {
      type: "media_strip";
      series: readonly {
        id: string;
        title: string;
        items: readonly { asset: string; caption: string; meta: string; ref?: number }[];
      }[];
    })
  | (PanelBlockBase & {
      type: "compare";
      before: { asset: string; caption: string };
      after: { asset: string; caption: string };
    })
  | (PanelBlockBase & { type: "text"; spans: readonly PanelTextSpan[] })
  | (PanelBlockBase & {
      type: "form";
      fields: readonly {
        name: string;
        label: string;
        kind: "text" | "number" | "select" | "toggle" | "runtime";
        value: unknown;
        error?: string;
      }[];
      submit: { action: PanelActionSpec };
    })
  | (PanelBlockBase & { type: "action"; action: PanelActionSpec })
  | (PanelBlockBase & { type: "menu"; label: string; items: readonly PanelActionSpec[] })
  | (PanelBlockBase & {
      type: "composer";
      placeholder: string;
      mentions: readonly string[];
      submit: { action: string; field: string };
    })
  | (PanelBlockBase & {
      type: "attention";
      sessions: readonly string[];
      items: readonly SwarmAttentionItem[];
    })
  | (PanelBlockBase & {
      type: "empty";
      text: string;
      hint?: string;
      action?: PanelActionSpec;
    });
