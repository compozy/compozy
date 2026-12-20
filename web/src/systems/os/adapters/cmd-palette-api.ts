import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { apiClient, apiErrorMessage, apiRequestFailed } from "@/lib/api-client";

import type {
  CmdPaletteApprovalDecision,
  CmdPaletteApprovalStatus,
  CmdPaletteAttachedClient,
  CmdPaletteCatalogResponse,
  CmdPaletteInvokeResult,
  CmdPalettePersonalization,
  CmdPaletteRankSignals,
  CmdPaletteViewEnvelope,
  CmdPaletteViewSessionEvent,
  CmdPaletteViewSessionOpenResponse,
} from "../lib/cmd-palette-types";
import { CMD_PALETTE_AGGREGATE_LENS_KEY } from "../lib/cmd-palette-query-keys";

export type CmdPaletteApiErrorKind = "daemon" | "malformed_response" | "transport";

export async function getPendingToolApproval(
  profile: string,
  approvalId: string,
  signal?: AbortSignal
): Promise<CmdPaletteApprovalStatus> {
  const { data, error, response } = await apiClient.GET("/api/tools/approvals/{id}", {
    params: { path: { id: approvalId }, query: { profile } },
    signal,
  });
  const fallback = m.shell_commands_failed_to_load_approval({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return responseData(data, response, fallback);
}

export async function resolvePendingToolApproval(
  profile: string,
  approvalId: string,
  decision: CmdPaletteApprovalDecision
): Promise<CmdPaletteApprovalStatus> {
  const { data, error, response } = await apiClient.POST("/api/tools/approvals/{id}/resolve", {
    params: { path: { id: approvalId }, query: { profile } },
    body: { decision },
  });
  const fallback = m.shell_commands_failed_to_record_approval_decision({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return responseData(data, response, fallback);
}

export interface CmdPaletteApiErrorMetadata {
  /** Daemon error code, e.g. `no_attached_shell`, `multiple_clients`, `already_running`. */
  readonly code?: string;
  /** Verbatim availability reason — the same string the catalog carries (BR-8). */
  readonly reason?: string;
  /** Attached client ids the daemon offers when targeting is ambiguous. */
  readonly clients?: readonly string[];
  /** Per-argument validation messages from a 422. */
  readonly fields?: Readonly<Record<string, string>>;
}

export class CmdPaletteApiError extends Error {
  public readonly code: string | undefined;
  public readonly reason: string | undefined;
  public readonly clients: readonly string[] | undefined;
  public readonly fields: Readonly<Record<string, string>> | undefined;

  constructor(
    message: string,
    public readonly status: number,
    public readonly kind: CmdPaletteApiErrorKind,
    metadata: CmdPaletteApiErrorMetadata = {}
  ) {
    super(message);
    this.name = "CmdPaletteApiError";
    this.code = metadata.code;
    this.reason = metadata.reason;
    this.clients = metadata.clients;
    this.fields = metadata.fields;
  }
}

function errorString(error: unknown, field: string): string | undefined {
  if (error == null || typeof error !== "object") return undefined;
  const value = Reflect.get(error, field);
  if (typeof value !== "string") return undefined;
  const normalized = value.trim();
  return normalized === "" ? undefined : normalized;
}

function errorClients(error: unknown): readonly string[] | undefined {
  if (error == null || typeof error !== "object") return undefined;
  const value = Reflect.get(error, "clients");
  if (!Array.isArray(value)) return undefined;
  const clients = value.filter((entry): entry is string => typeof entry === "string");
  return clients.length === 0 ? undefined : clients;
}

function errorFields(error: unknown): Readonly<Record<string, string>> | undefined {
  if (error == null || typeof error !== "object") return undefined;
  const value = Reflect.get(error, "fields");
  if (value == null || typeof value !== "object" || Array.isArray(value)) return undefined;
  const fields: Record<string, string> = {};
  for (const [key, entry] of Object.entries(value)) {
    if (typeof entry === "string") fields[key] = entry;
  }
  return Object.keys(fields).length === 0 ? undefined : fields;
}

function daemonErrorMetadata(error: unknown): CmdPaletteApiErrorMetadata {
  const code = errorString(error, "error");
  const reason = errorString(error, "reason");
  const clients = errorClients(error);
  const fields = errorFields(error);
  return {
    ...(code ? { code } : {}),
    ...(reason ? { reason } : {}),
    ...(clients ? { clients } : {}),
    ...(fields ? { fields } : {}),
  };
}

function responseError(fallback: string, response: Response, error: unknown): CmdPaletteApiError {
  const metadata = daemonErrorMetadata(error);
  // The daemon's `message` carries the operator-facing sentence; `error` is the
  // stable code. Prefer the message, fall back to the reason, then the code.
  const daemonMessage =
    errorString(error, "message") ?? metadata.reason ?? apiErrorMessage(error) ?? undefined;
  return new CmdPaletteApiError(
    daemonMessage ?? `${fallback} (${response.status})`,
    response.status,
    daemonMessage === undefined ? "transport" : "daemon",
    metadata
  );
}

function responseData<T>(data: T | undefined, response: Response, fallback: string): T {
  if (data === undefined) {
    throw new CmdPaletteApiError(
      m.shell_commands_empty_response(
        { fallback, status: response.status },
        { locale: getLocale() }
      ),
      response.status,
      "malformed_response"
    );
  }
  return data;
}

function requireArray<T>(
  value: T[] | undefined,
  response: Response,
  fallback: string,
  field: string
): T[] {
  if (!Array.isArray(value)) {
    throw new CmdPaletteApiError(
      m.shell_commands_missing(
        { fallback, field, status: response.status },
        { locale: getLocale() }
      ),
      response.status,
      "malformed_response"
    );
  }
  return value;
}

/**
 * Turns the shell's profile key into the daemon's scope params. Every palette
 * read carries one: the lens is either a real profile or the explicit aggregate,
 * and absence would silently mean `default` (ADR-016).
 */
function profileScopeQuery(profileKey: string): { profile: string } | { all_profiles: true } {
  const normalized = profileKey.trim();
  return normalized === "" || normalized === CMD_PALETTE_AGGREGATE_LENS_KEY
    ? { all_profiles: true }
    : { profile: normalized };
}

/**
 * The catalog for one workspace, resolved against one attached client.
 *
 * `client` is what makes client-context predicates resolvable: listing without
 * it reports `requires an attached shell` rather than auto-selecting an
 * attachment (Part II § API Endpoints).
 */
export async function listCmdPaletteCommands(
  workspaceId: string,
  profileKey: string,
  clientId: string | null,
  signal?: AbortSignal
): Promise<CmdPaletteCatalogResponse> {
  const client = clientId?.trim() || undefined;
  const { data, error, response } = await apiClient.GET("/api/cmd-palette/commands", {
    params: {
      query: {
        workspace: workspaceId,
        ...(client ? { client } : {}),
        ...profileScopeQuery(profileKey),
      },
    },
    signal,
  });
  const fallback = m.shell_commands_failed_to_load_the_command_catalog({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const envelope = responseData(data, response, fallback);
  requireArray(envelope.commands, response, fallback, "commands");
  requireArray(envelope.sources, response, fallback, "sources");
  if (typeof envelope.catalog_revision !== "string" || envelope.catalog_revision.trim() === "") {
    throw new CmdPaletteApiError(
      `${fallback}: missing catalog_revision (${response.status})`,
      response.status,
      "malformed_response"
    );
  }
  return envelope;
}

export async function listCmdPaletteClients(
  workspaceId: string,
  signal?: AbortSignal
): Promise<CmdPaletteAttachedClient[]> {
  const { data, error, response } = await apiClient.GET("/api/cmd-palette/clients", {
    params: { query: { workspace: workspaceId } },
    signal,
  });
  const fallback = m.shell_commands_failed_to_list_attached_clients({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const envelope = responseData(data, response, fallback);
  return requireArray(envelope, response, fallback, "clients");
}

export async function getCmdPaletteView(
  workspaceId: string,
  profileKey: string,
  viewId: string,
  signal?: AbortSignal
): Promise<CmdPaletteViewEnvelope> {
  const { data, error, response } = await apiClient.GET("/api/cmd-palette/views/{id}", {
    params: {
      path: { id: viewId },
      query: { workspace: workspaceId, ...profileScopeQuery(profileKey) },
    },
    signal,
  });
  const fallback = m.shell_commands_failed_to_load({ viewId }, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const envelope = responseData(data, response, fallback);
  if (
    typeof envelope.revision !== "string" ||
    envelope.revision.trim() === "" ||
    typeof envelope.stream_epoch !== "string" ||
    envelope.stream_epoch.trim() === ""
  ) {
    throw new CmdPaletteApiError(
      m.shell_commands_missing_revision_fence(
        { fallback, status: response.status },
        { locale: getLocale() }
      ),
      response.status,
      "malformed_response"
    );
  }
  return envelope;
}

const CLIENT_TOKEN_HEADER = "X-Compozy-Client-Token";

export async function openCmdPaletteViewSession(
  workspaceId: string,
  profile: string,
  viewId: string,
  attachmentToken: string,
  args: Readonly<Record<string, unknown>> = {},
  signal?: AbortSignal
): Promise<CmdPaletteViewSessionOpenResponse> {
  const { data, error, response } = await apiClient.POST("/api/cmd-palette/views/{id}/open", {
    params: {
      path: { id: viewId },
      header: { [CLIENT_TOKEN_HEADER]: attachmentToken },
      // Opening a programmable view runs extension code under an owner, so the
      // session is bound to the acting profile rather than resolved to default.
      query: { profile },
    },
    body: { workspace: workspaceId, args: { ...args } },
    signal,
  });
  const fallback = m.shell_commands_failed_to_open({ viewId }, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return requireViewSessionOpen(data, response, fallback);
}

function requireViewSessionOpen(
  data: CmdPaletteViewSessionOpenResponse | undefined,
  response: Response,
  fallback: string
): CmdPaletteViewSessionOpenResponse {
  const envelope = responseData(data, response, fallback);
  const token = envelope.stream_token?.trim() ?? "";
  const session = envelope.view_session?.trim() ?? "";
  const frame = envelope.first_frame;
  if (
    token === "" ||
    session === "" ||
    frame == null ||
    typeof frame.revision !== "string" ||
    frame.revision.trim() === "" ||
    typeof frame.view_session !== "string" ||
    frame.view_session.trim() === ""
  ) {
    throw new CmdPaletteApiError(
      m.shell_commands_missing_session_envelope(
        { fallback, status: response.status },
        { locale: getLocale() }
      ),
      response.status,
      "malformed_response"
    );
  }
  return envelope;
}

export async function admitCmdPaletteViewSessionEvent(
  viewSession: string,
  attachmentToken: string,
  event: CmdPaletteViewSessionEvent,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.POST(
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
    throw responseError(
      m.shell_commands_failed_to_send_a_view_event({}, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function closeCmdPaletteViewSession(
  viewSession: string,
  attachmentToken: string,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/cmd-palette/view-sessions/{session}", {
    params: {
      path: { session: viewSession },
      header: { [CLIENT_TOKEN_HEADER]: attachmentToken },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw responseError(
      m.shell_commands_failed_to_close_the_view_session({}, { locale: getLocale() }),
      response,
      error
    );
  }
}

export function cmdPaletteViewSessionStreamURL(viewSession: string, streamToken: string): string {
  const session = encodeURIComponent(viewSession);
  const token = encodeURIComponent(streamToken);
  return `/api/cmd-palette/view-sessions/${session}/stream?token=${token}`;
}

export interface CmdPaletteInvokeInput {
  readonly workspaceId: string;
  /** The profile the command runs as — the acting destination, never the aggregate. */
  readonly profile: string;
  readonly commandId: string;
  readonly args?: Readonly<Record<string, unknown>>;
  readonly clientId?: string | null;
  /** Attached-client proof; omitted on control-plane invokes with no token. */
  readonly attachmentToken?: string | null;
}

/**
 * Runs a daemon-executed command. Client-executed operations never come through
 * here — the seam runs them locally against the coordinators (ADR-006).
 */
export async function invokeCmdPaletteCommand(
  input: CmdPaletteInvokeInput,
  signal?: AbortSignal
): Promise<CmdPaletteInvokeResult> {
  const client = input.clientId?.trim() || undefined;
  const attachmentToken = input.attachmentToken?.trim() ?? "";
  const { data, error, response } = await apiClient.POST("/api/cmd-palette/commands/{id}/invoke", {
    params: {
      path: { id: input.commandId },
      header: { [CLIENT_TOKEN_HEADER]: attachmentToken },
      // Invocation acts as a profile rather than looking through one, so it
      // carries the acting destination and never the aggregate. Omitting it
      // would run the command under `default` from whichever profile invoked it.
      query: { profile: input.profile },
    },
    body: {
      workspace: input.workspaceId,
      args: { ...input.args },
      ...(client ? { client } : {}),
    },
    signal,
  });
  const fallback = m.shell_commands_failed_to_run(
    { commandId: input.commandId },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return responseData(data, response, fallback);
}

export async function getCmdPaletteRankSignals(
  workspaceId: string,
  profileKey: string,
  signal?: AbortSignal
): Promise<CmdPaletteRankSignals> {
  const { data, error, response } = await apiClient.GET("/api/cmd-palette/rank-signals", {
    params: { query: { workspace: workspaceId, ...profileScopeQuery(profileKey) } },
    signal,
  });
  const fallback = m.shell_commands_failed_to_load_command_palette_rank_signals(
    {},
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return responseData(data, response, fallback);
}

export async function recordCmdPaletteUsage(
  workspaceId: string,
  profileKey: string,
  commandId: string,
  query: string,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.POST("/api/cmd-palette/usage", {
    body: { workspace: workspaceId, command_id: commandId, query },
    params: { query: profileScopeQuery(profileKey) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw responseError(
      m.shell_commands_failed_to_record_command_palette_usage({}, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function setCmdPalettePin(
  workspaceId: string,
  profile: string,
  commandId: string,
  pinned: boolean,
  signal?: AbortSignal
): Promise<boolean> {
  const request = pinned ? apiClient.PUT : apiClient.DELETE;
  const { data, error, response } = await request("/api/cmd-palette/pins/{id}", {
    // Pinning acts as a profile rather than looking through one, so the
    // aggregate is refused upstream and only the scoped selector is sent.
    params: { path: { id: commandId }, query: { workspace: workspaceId, profile } },
    signal,
  });
  const fallback = pinned
    ? m.shell_commands_failed_to_pin_command({}, { locale: getLocale() })
    : m.shell_commands_failed_to_unpin_command({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return responseData(data, response, fallback).pinned;
}

export async function getCmdPalettePersonalization(
  workspaceId: string,
  profileKey: string,
  signal?: AbortSignal
): Promise<CmdPalettePersonalization> {
  const { data, error, response } = await apiClient.GET("/api/cmd-palette/personalization", {
    params: { query: { workspace: workspaceId, ...profileScopeQuery(profileKey) } },
    signal,
  });
  const fallback = m.shell_commands_failed_to_load_command_palette_personalization(
    {},
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return responseData(data, response, fallback);
}

export async function resetCmdPalettePersonalization(
  workspaceId: string,
  profile: string,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/cmd-palette/personalization", {
    params: { query: { workspace: workspaceId, profile } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw responseError(
      m.shell_commands_failed_to_reset_command_palette_personalization({}, { locale: getLocale() }),
      response,
      error
    );
  }
}
