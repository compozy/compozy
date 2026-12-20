import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import {
  apiClientFor,
  apiErrorMessage,
  apiRequestFailed,
  computerApiPath,
  requireResponseData,
} from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";
// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import { sessionWorkspacePath } from "@/systems/session/adapters/session-workspace-path";

import type {
  PanelActionRequest,
  PanelActionResponse,
  PanelErrorPayload,
  PanelListResponse,
  PanelOpenRequest,
  PanelOpenResponse,
} from "../types";

const CLIENT_TOKEN_HEADER = "X-Compozy-Client-Token";

/** A refused panel request with the daemon's error code (`_dx.md` "Errors"). */
export class SessionPanelApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details: Record<string, unknown>;

  constructor(
    message: string,
    status: number,
    code: string,
    details: Record<string, unknown> = {}
  ) {
    super(message);
    this.name = "SessionPanelApiError";
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Reads `{error: {code, message, details}}`; any other body keeps the HTTP status as the code. */
export function sessionPanelError(
  response: Response | undefined,
  body: unknown,
  fallback: string
): SessionPanelApiError {
  const status = response?.status ?? 0;
  const envelope = isRecord(body) && isRecord(body.error) ? body : { error: body };
  const error: Partial<PanelErrorPayload> | undefined = isRecord(envelope.error)
    ? (envelope.error as Partial<PanelErrorPayload>)
    : undefined;
  const code = typeof error?.code === "string" && error.code !== "" ? error.code : `http_${status}`;
  const message =
    typeof error?.message === "string" && error.message !== ""
      ? (apiErrorMessage(envelope) ?? error.message)
      : fallback;
  return new SessionPanelApiError(
    message,
    status,
    code,
    isRecord(error?.details) ? error.details : {}
  );
}

export interface PanelScope {
  workspaceId: string;
  sessionId: string;
  /** Absent: the daemon acts in the session owner's profile. */
  profile?: string;
  /**
   * The computer that runs the session. A remote computer's panels go through the local
   * controller's `/c/{computer_id}` bridge, and the remote daemon binds them to this device.
   */
  computerId?: ComputerId;
}

function profileQuery(scope: PanelScope) {
  return scope.profile ? { profile: scope.profile } : {};
}

function panelPath(scope: PanelScope) {
  return {
    workspace_id: sessionWorkspacePath(scope.workspaceId),
    session_id: scope.sessionId,
  };
}

/** Lists the panels active on one session, with health and badges (`GET …/panels`). */
export async function listSessionPanels(
  scope: PanelScope,
  signal?: AbortSignal
): Promise<PanelListResponse> {
  const { data, error, response } = await apiClientFor(scope.computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/panels",
    { params: { path: panelPath(scope), query: profileQuery(scope) }, signal }
  );
  const fallback = m.panels_couldnt_load_the_session_panels({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw sessionPanelError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

/**
 * Opens a program view session for one panel with the session as daemon-stamped context. A remote
 * computer has no client attachment for this host, so an empty attachment workspace sends no header.
 */
export async function openSessionPanel(
  scope: PanelScope,
  panel: string,
  body: PanelOpenRequest,
  attachmentWorkspace: string,
  signal?: AbortSignal
): Promise<PanelOpenResponse> {
  const { data, error, response } = await apiClientFor(scope.computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/panels/{panel}/open",
    {
      params: {
        path: { ...panelPath(scope), panel },
        query: profileQuery(scope),
        header: attachmentWorkspace
          ? { "X-Compozy-Client-Workspace": attachmentWorkspace }
          : undefined,
      },
      body,
      signal,
    }
  );
  const fallback = m.panels_couldnt_open_the_panel({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw sessionPanelError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

/** Runs the action binding that the daemon served in `body.revision` (ADR-007). */
export async function invokeSessionPanelAction(
  scope: PanelScope,
  panel: string,
  body: PanelActionRequest,
  signal?: AbortSignal
): Promise<PanelActionResponse> {
  const { data, error, response } = await apiClientFor(scope.computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/panels/{panel}/actions",
    {
      params: { path: { ...panelPath(scope), panel }, query: profileQuery(scope) },
      body,
      signal,
    }
  );
  const fallback = m.panels_the_action_failed({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw sessionPanelError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

export interface PanelViewEvent {
  handler: string;
  args?: unknown[];
  revision: string;
  seq: number;
}

/**
 * Sends one program event or control event (`resync`, `visibility`) to the panel's view session. A
 * remote computer's daemon proves the bridged device, so its attachment token stays empty.
 */
export async function sendPanelViewEvent(
  viewSession: string,
  attachmentToken: string,
  event: PanelViewEvent,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<void> {
  const { error, response } = await apiClientFor(computerId).POST(
    "/api/cmd-palette/view-sessions/{session}/events",
    {
      params: {
        path: { session: viewSession },
        header: { [CLIENT_TOKEN_HEADER]: attachmentToken },
      },
      body: event,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    const fallback = m.panels_the_panel_didnt_accept_the_event({}, { locale: getLocale() });
    if (isRecord(error) && typeof error.error === "string") {
      const message = typeof error.message === "string" ? error.message : fallback;
      throw new SessionPanelApiError(message, response?.status ?? 0, error.error);
    }
    throw sessionPanelError(response, error, fallback);
  }
}

/** Closes the panel's view session; the program session ends with it. */
export async function closePanelViewSession(
  viewSession: string,
  attachmentToken: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<void> {
  const { error, response } = await apiClientFor(computerId).DELETE(
    "/api/cmd-palette/view-sessions/{session}",
    {
      params: {
        path: { session: viewSession },
        header: { [CLIENT_TOKEN_HEADER]: attachmentToken },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw sessionPanelError(
      response,
      error,
      m.panels_couldnt_close_the_panel_session({}, { locale: getLocale() })
    );
  }
}

/** The SSE stream of one panel view session (the existing view-session stream route). */
export function panelViewStreamURL(
  viewSession: string,
  streamToken: string,
  computerId?: ComputerId
): string {
  return computerApiPath(
    computerId,
    `/api/cmd-palette/view-sessions/${encodeURIComponent(viewSession)}/stream?token=${encodeURIComponent(streamToken)}`
  );
}

/** The SSE event name that carries a view frame. */
export const PANEL_FRAME_EVENT = "cmd_palette.view.frame";

/** The daemon's asset id rule (`internal/sessionpanel` `validatePanelAsset`): one local name. */
const LOCAL_ASSET_ID = /^[^/\\:%?#]+$/;

/**
 * The same-origin URL of a registered extension asset (`GET …/extensions/{extension}/assets/{asset}`),
 * in the panel's computer, workspace and profile. Any other reference, such as a remote URL, gets no
 * URL: the host never loads a third-party image for a panel (US-034).
 */
export function extensionAssetUrl(
  scope: PanelScope,
  extension: string,
  asset: string | undefined,
  attempt = 0
): string | null {
  if (!asset || asset === "." || asset === ".." || !LOCAL_ASSET_ID.test(asset)) return null;
  const path = [
    "/api/workspaces",
    encodeURIComponent(sessionWorkspacePath(scope.workspaceId)),
    "extensions",
    encodeURIComponent(extension),
    "assets",
    encodeURIComponent(asset),
  ].join("/");
  const query = new URLSearchParams();
  if (scope.profile) query.set("profile", scope.profile);
  // A retry is a new URL, so the browser asks the daemon again after a failed load.
  if (attempt > 0) query.set("attempt", String(attempt));
  const search = query.toString();
  return computerApiPath(scope.computerId, search ? `${path}?${search}` : path);
}
