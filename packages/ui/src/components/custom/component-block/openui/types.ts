/**
 * Host contract for agent-authored `openui` fences. `packages/ui` stays session-agnostic: the
 * host supplies the session library, the persisted snapshots of the message, and the resolver
 * that persists extension nodes. Only `Link` and `Copy` actions exist in agent fences.
 */
import type { ComponentType, ReactNode } from "react";

import type {
  ComponentBlockActionProps,
  ComponentBlockErrorCode,
  ComponentLiveState,
  ComponentProvenance,
  TranscriptBlock,
} from "../types";

/** The JSON Schema library from `GET …/components/library`: one `$defs` entry per OpenUI name. */
export interface OpenUILibrarySchema {
  $defs?: Record<string, unknown>;
}

export type OpenUIComponentStatus = "ok" | "extension_inactive" | "name_conflict";

/** One agent-callable extension component of the session library. */
export interface OpenUIComponentDescriptor {
  /** Agent-facing name, for example `Ext_Linear_IssueCard`. */
  openuiName: string;
  /** Full component id, for example `ext.linear.issue_card`. */
  id: string;
  /** Manifest title, for example "Linear issue". */
  title: string;
  /** `extension_inactive` components are absent from the schema and show a notice. */
  status: OpenUIComponentStatus;
  /** The component streams live frames while its render is visible. */
  live?: boolean;
}

export interface OpenUILibrary {
  /** Fallback entry component when the fence has no `root` statement. */
  root: string;
  schema: OpenUILibrarySchema;
  components: readonly OpenUIComponentDescriptor[];
}

/** A persisted agent-origin `data-compozy-component` part of the message. */
export interface OpenUISnapshot {
  fenceIndex: number;
  nodePath: string;
  openuiName: string;
  /** Full component id, for example `ext.linear.issue_card`. */
  componentId: string;
  title: string;
  status: "pending" | "ok" | "error";
  /** Daemon error code of a failed render. */
  errorCode?: ComponentBlockErrorCode;
  block: TranscriptBlock | null;
  /** The persisted block id that action routes address. */
  blockId?: string;
  /** The persisted render streams live frames while it is visible. */
  live?: boolean;
}

/** The body of `POST …/components/resolve`, without the host-owned entry key. */
export interface OpenUIResolveRequest {
  /** Zero-based index of the fence in the message. */
  fenceIndex: number;
  /** Position of the node in the fence, for example `root/1`. */
  nodePath: string;
  openuiName: string;
  /** Full component id of the current descriptor. */
  component: string;
  props: Record<string, unknown>;
}

/**
 * The resolver outcome. `notice` is a persisted render failure or a disabled extension, `limit`
 * is the per-message resolve limit, and `dropped` is a node the daemon refuses as unknown or
 * invalid.
 */
export type OpenUIResolveResult =
  | { kind: "block"; block: TranscriptBlock; blockId?: string; live?: boolean }
  | { kind: "notice"; code: ComponentBlockErrorCode }
  | { kind: "limit" }
  | { kind: "dropped" };

export type OpenUIResolveExtensionNode = (
  request: OpenUIResolveRequest
) => Promise<OpenUIResolveResult>;

/** Host provenance for an extension node: the mark and title shown with its render. */
export type OpenUIProvenanceResolver = (
  componentId: string,
  block: TranscriptBlock | null
) => ComponentProvenance | undefined;

/** What a host passes to every `openui` fence in one markdown document. */
export interface OpenUIFenceHost {
  /** `undefined` while the library loads (skeleton); `null` when it is unavailable (code block). */
  library: OpenUILibrary | null | undefined;
  snapshots?: readonly OpenUISnapshot[];
  /** Number of `openui` fences in earlier text parts of the same message. */
  fenceIndexOffset?: number;
  /**
   * The code of every `openui` fence in the message, by message fence index. Extension nodes of
   * earlier fences then take their share of the message resolve limit first.
   */
  messageFences?: readonly string[];
  resolveExtensionNode?: OpenUIResolveExtensionNode;
  provenance?: OpenUIProvenanceResolver;
  /**
   * Host action wiring, rendered around the fence card and around each persisted extension
   * render. Without it, only `url` and `copy` actions run and `choice` options stay static.
   */
  ActionScope?: ComponentType<OpenUIActionScopeProps>;
}

/** What a scope shows: the current live frame of a live render, else the persisted block. */
export interface OpenUIBlockView {
  block: TranscriptBlock;
  live: ComponentLiveState;
}

/**
 * One block's action scope. `blockId` is the persisted extension render the action routes
 * address, or `null` for the fence's own built-in nodes, which have only `url`, `copy`, and
 * `choice`. A `live` render gets its live session from the host, which passes the frame to show.
 */
export interface OpenUIActionScopeProps {
  blockId: string | null;
  block: TranscriptBlock;
  /** Full component id of an extension render, for example `ext.linear.issue_card`. */
  componentId?: string;
  /** The persisted extension render streams live frames while it is visible. */
  live?: boolean;
  children: (actions: ComponentBlockActionProps, view: OpenUIBlockView) => ReactNode;
}
