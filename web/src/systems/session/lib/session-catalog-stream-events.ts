import type { ComputerId } from "@/lib/computer-scope";

import type { SessionCatalogEventPayload } from "../types";
import type { SessionCatalogStreamStatus } from "./session-catalog-stream-coverage";

// Covers multiple transport backoff attempts without introducing another read.
const SESSION_CATALOG_DISCONNECT_GRACE_MS = 10_000;

export const SESSION_CATALOG_CHANGED_EVENT = "session_catalog_changed";
export const AGENT_INSTANCE_UPDATED_EVENT = "agent_instance.updated";
/** Transition edges — ephemeral delivery signals, never a state patch. */
export const SESSION_ATTENTION_CHANGED_EVENT = "session_attention_changed";
/** Sanitized agent-sent notifications riding the same stream. */
export const OPERATOR_NOTIFICATION_EVENT = "operator_notification";
/** A provider ended an MCP sign-in: no session, never replayed (the bell keeps it). */
export const MCP_AUTH_GRANT_REJECTED_EVENT = "mcp_auth_grant_rejected";
/** A side chat of `session_id` was created, changed, closed or deleted (`_dx.md`). */
export const SESSION_SIDE_CHANGED_EVENT = "session_side_changed";
/** A session received a message. A daemon older than the message list never sends it. */
export const SESSION_MESSAGE_EVENT = "session.message";

export interface SessionCatalogEventSource {
  addEventListener: (type: string, listener: EventListenerOrEventListenerObject) => void;
  removeEventListener: (type: string, listener: EventListenerOrEventListenerObject) => void;
  close: () => void;
}

export type SessionCatalogEventSourceFactory = (url: string) => SessionCatalogEventSource;

/** One item of the message list. It has no message text. */
export interface SessionMessageEventPayload {
  id: string;
  kind: string;
  created_at: string;
  /** The fields stay absent when the reader cannot see the sender. */
  from?: {
    computer_id?: string;
    computer_name?: string;
    session_id?: string;
    title?: string;
    agent_name?: string;
    hidden?: boolean;
  };
  to: { session_id: string; workspace_id: string };
}

/** `computerId` is the computer whose session received the message. */
export type SessionMessageHandler = (
  message: SessionMessageEventPayload,
  computerId: ComputerId
) => void;

export function parseSessionCatalogEvent(
  event: Event
):
  | SessionCatalogEventPayload
  | "workspace_layout"
  | "history_cleanup"
  | { labelCatalog: true; profile_name?: string }
  | undefined {
  if (!(event instanceof MessageEvent) || typeof event.data !== "string") return undefined;
  try {
    const payload = JSON.parse(event.data) as Partial<SessionCatalogEventPayload> & {
      kind?: string;
      profile_name?: string;
    };
    if (payload.kind === "workspace_layout" || payload.kind === "history_cleanup")
      return payload.kind;
    if (payload.kind === "label_catalog") {
      return {
        labelCatalog: true,
        profile_name: typeof payload.profile_name === "string" ? payload.profile_name : undefined,
      };
    }
    // A folder or manual-order change names its workspace but no session.
    if (payload.kind === "layout") {
      return typeof payload.workspace_id === "string" && payload.workspace_id.trim() !== ""
        ? (payload as SessionCatalogEventPayload)
        : undefined;
    }
    if (
      (payload.kind !== "upserted" && payload.kind !== "deleted") ||
      typeof payload.workspace_id !== "string" ||
      typeof payload.session_id !== "string" ||
      payload.session_id.trim() === ""
    ) {
      return undefined;
    }
    return payload as SessionCatalogEventPayload;
  } catch {
    return undefined;
  }
}

export function parseNamedEvent<T extends object>(
  event: Event,
  required: readonly (keyof T & string)[]
): T | undefined {
  if (!(event instanceof MessageEvent) || typeof event.data !== "string") return undefined;
  try {
    const payload = JSON.parse(event.data) as Record<string, unknown>;
    for (const key of required) {
      const value = payload[key];
      if (typeof value !== "string" || value.trim() === "") return undefined;
    }
    return payload as T;
  } catch {
    return undefined;
  }
}

export function parseSessionMessageEvent(event: Event): SessionMessageEventPayload | undefined {
  const message = parseNamedEvent<SessionMessageEventPayload>(event, ["id", "kind", "created_at"]);
  return typeof message?.to?.session_id === "string" ? message : undefined;
}

/** A stream stays live through short reconnects. It is stale only after the grace time. */
export function createCatalogStreamLiveness(
  onStatusChange: (status: Exclude<SessionCatalogStreamStatus, "disabled">) => void
) {
  let staleTimer: ReturnType<typeof setTimeout> | undefined;
  const close = () => {
    if (staleTimer !== undefined) clearTimeout(staleTimer);
    staleTimer = undefined;
  };
  return {
    live() {
      close();
      onStatusChange("live");
    },
    lost() {
      if (staleTimer !== undefined) return;
      staleTimer = setTimeout(() => {
        staleTimer = undefined;
        onStatusChange("stale");
      }, SESSION_CATALOG_DISCONNECT_GRACE_MS);
    },
    close,
  };
}
