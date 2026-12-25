import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extensions";
import { apiClient, apiErrorMessage, apiRequestFailed } from "@/lib/api-client";

import {
  extensionOperationErrorMetadata,
  type ExtensionOperationErrorMetadata,
} from "./extension-operation-error";

import type {
  ExtensionEnablement,
  ExtensionEntry,
  ExtensionInputsState,
  ExtensionInstallRequest,
  ExtensionInstallPreview,
  ExtensionInstanceScope,
  ExtensionKitInventory,
  ExtensionLogsSnapshot,
  ExtensionProvenance,
  ExtensionRemovedBuiltin,
  ExtensionRestoreResult,
  ExtensionSetInputsRequest,
  ExtensionUpdateRequest,
} from "../types";

/** Profile-aware instance selector used by inventory reads and lifecycle mutations. */
function instanceQuery(
  scope: ExtensionInstanceScope | undefined
): { profile?: string; workspace?: string } | undefined {
  const workspace = scope?.workspaceId?.trim() ?? "";
  const profile = scope?.profileName?.trim() ?? "";
  if (workspace === "" && profile === "") return undefined;
  return {
    ...(profile ? { profile } : {}),
    ...(workspace ? { workspace } : {}),
  };
}

export type ExtensionsApiErrorKind = "daemon" | "malformed_response" | "transport";

export type ExtensionsApiErrorMetadata = ExtensionOperationErrorMetadata;

export class ExtensionsApiError extends Error {
  /** Daemon error code, e.g. `extension_kind_removed`. */
  public readonly code: string | undefined;

  /** Digest the daemon expects consent for; the remediation for a missing or stale confirm. */
  public readonly installedOrigin: ExtensionsApiErrorMetadata["installedOrigin"];
  public readonly listedDigest: string | undefined;
  public readonly fetchedDigest: string | undefined;
  public readonly inputId: string | undefined;
  public readonly requiredInputs: readonly string[] | undefined;
  public readonly inputDefinitions: ExtensionsApiErrorMetadata["inputDefinitions"];

  constructor(
    message: string,
    public readonly status: number,
    public readonly kind: ExtensionsApiErrorKind,
    metadata: ExtensionsApiErrorMetadata = {}
  ) {
    super(message);
    this.name = "ExtensionsApiError";
    this.code = metadata.code;
    this.listedDigest = metadata.listedDigest;
    this.installedOrigin = metadata.installedOrigin;
    this.fetchedDigest = metadata.fetchedDigest;
    this.inputId = metadata.inputId;
    this.requiredInputs = metadata.requiredInputs;
    this.inputDefinitions = metadata.inputDefinitions;
  }
}

function responseError(fallback: string, response: Response, error: unknown): ExtensionsApiError {
  const daemonMessage = apiErrorMessage(error);
  return new ExtensionsApiError(
    daemonMessage ?? (response.status ? `${fallback} (${response.status})` : fallback),
    response.status,
    daemonMessage ? "daemon" : "transport",
    extensionOperationErrorMetadata(error)
  );
}

function responseData<T>(data: T | undefined, response: Response, fallback: string): T {
  if (data === undefined) {
    throw new ExtensionsApiError(
      m.extensions_fallback_empty_response_status(
        { fallback, status: response.status },
        { locale: getLocale() }
      ),
      response.status,
      "malformed_response"
    );
  }
  return data;
}

function malformedField(fallback: string, field: string, response: Response): ExtensionsApiError {
  return new ExtensionsApiError(
    m.extensions_fallback_missing_field_status(
      { fallback, field, status: response.status },
      { locale: getLocale() }
    ),
    response.status,
    "malformed_response"
  );
}

function requiredArray<T>(
  value: T[] | undefined,
  response: Response,
  fallback: string,
  field: string
): T[] {
  if (!Array.isArray(value)) throw malformedField(fallback, field, response);
  return value;
}

function requiredObject<T extends object>(
  value: T | undefined,
  response: Response,
  fallback: string,
  field: string
): T {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw malformedField(fallback, field, response);
  }
  return value;
}

function requiredString(
  value: string | undefined,
  response: Response,
  fallback: string,
  field: string
): string {
  if (typeof value !== "string" || value.trim() === "") {
    throw malformedField(fallback, field, response);
  }
  return value;
}

function requiredBoolean(
  value: boolean | undefined,
  response: Response,
  fallback: string,
  field: string
): boolean {
  if (typeof value !== "boolean") throw malformedField(fallback, field, response);
  return value;
}

export async function listExtensions(
  scope?: ExtensionInstanceScope,
  signal?: AbortSignal
): Promise<ExtensionEntry[]> {
  const { data, error, response } = await apiClient.GET("/api/extensions", {
    params: { query: instanceQuery(scope) },
    signal,
  });
  if (apiRequestFailed(response, error))
    throw responseError(
      m.extensions_failed_to_list_extensions({}, { locale: getLocale() }),
      response,
      error
    );
  const fallback = m.extensions_failed_to_list_extensions({}, { locale: getLocale() });
  const envelope = responseData(data, response, fallback);
  return requiredArray(envelope.extensions, response, fallback, "extensions").map(extension => ({
    ...extension,
    mcp_servers: extension.mcp_servers ?? [],
    inputs: extension.inputs ?? [],
    missing_inputs: extension.missing_inputs ?? [],
  }));
}

export async function listExtensionLogs(
  name: string,
  options: ExtensionInstanceScope & { after?: number; streamEpoch?: string } = {},
  signal?: AbortSignal
): Promise<ExtensionLogsSnapshot> {
  const after =
    options.after !== undefined && options.after > 0 ? String(options.after) : undefined;
  const streamEpoch = options.streamEpoch?.trim() || undefined;
  const { data, error, response } = await apiClient.GET("/api/extensions/{name}/logs", {
    params: {
      path: { name },
      query: { ...instanceQuery(options), after, stream_epoch: streamEpoch },
    },
    signal,
  });
  const fallback = m.extensions_failed_to_load_logs_for_name({ name }, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const envelope = responseData(data, response, fallback);
  return {
    logs: requiredArray(envelope.logs, response, fallback, "logs"),
    stream_epoch: requiredString(envelope.stream_epoch, response, fallback, "stream_epoch"),
  };
}

export async function getExtensionProvenance(
  name: string,
  signal?: AbortSignal
): Promise<ExtensionProvenance> {
  const { data, error, response } = await apiClient.GET("/api/extensions/{name}/provenance", {
    params: { path: { name } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw responseError(
      m.extensions_failed_to_load_provenance_for_name({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  const fallback = m.extensions_failed_to_load_provenance_for_name(
    { name },
    { locale: getLocale() }
  );
  const envelope = responseData(data, response, fallback);
  return requiredObject(envelope.provenance, response, fallback, "provenance");
}

export async function setExtensionEnablement(
  name: string,
  profile: string,
  enabled: boolean,
  signal?: AbortSignal
): Promise<ExtensionEnablement> {
  const { data, error, response } = await apiClient.PUT("/api/extensions/{name}/enablement", {
    params: { path: { name } },
    body: { enabled, profile: profile.trim() },
    signal,
  });
  const fallback = m.extensions_failed_to_change_name_in_profile_profile(
    { name, profile },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const enablement = responseData(data, response, fallback);
  requiredString(enablement.profile, response, fallback, "profile");
  requiredBoolean(enablement.enabled, response, fallback, "enabled");
  return enablement;
}

export async function previewExtensionInstall(
  body: ExtensionInstallRequest,
  signal?: AbortSignal
): Promise<ExtensionInstallPreview> {
  const { data, error, response } = await apiClient.POST("/api/extensions/preview-install", {
    body,
    signal,
  });
  const fallback = m.extensions_failed_to_preview_extension_install({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const preview = responseData(data, response, fallback);
  requiredString(preview.name, response, fallback, "name");
  requiredArray(preview.declared_profiles, response, fallback, "declared_profiles");
  requiredArray(preview.placements, response, fallback, "placements");
  requiredArray(preview.inputs, response, fallback, "inputs");
  return preview;
}

export async function updateExtension(
  name: string,
  body: ExtensionUpdateRequest,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.PUT("/api/extensions/{name}", {
    params: { path: { name } },
    body,
    signal,
  });
  if (apiRequestFailed(response, error))
    throw responseError(
      m.extensions_failed_to_update_name({ name }, { locale: getLocale() }),
      response,
      error
    );
}

/** Shipped and live resources for the selected extension workspace and profile. */
export async function getExtensionInventory(
  name: string,
  scope: ExtensionInstanceScope = {},
  signal?: AbortSignal
): Promise<ExtensionKitInventory> {
  const { data, error, response } = await apiClient.GET("/api/extensions/{name}/inventory", {
    params: { path: { name }, query: instanceQuery(scope) },
    signal,
  });
  const fallback = m.extensions_failed_to_load_kit_inventory_for_name(
    { name },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const envelope: ExtensionKitInventory = responseData(data, response, fallback);
  requiredArray(envelope.items, response, fallback, "items");
  const extension = requiredString(envelope.extension, response, fallback, "extension");
  requiredBoolean(envelope.enabled, response, fallback, "enabled");
  if (extension !== name) {
    throw new ExtensionsApiError(
      m.extensions_fallback_extension_identity_mismatch_status(
        {
          fallback,
          status: response.status,
        },
        { locale: getLocale() }
      ),
      response.status,
      "malformed_response"
    );
  }
  return envelope;
}

/** Setup addresses one instance: a workspace row by its id, otherwise the global row. */
function inputsQuery(scope: ExtensionInstanceScope) {
  const workspace = scope.workspaceId?.trim() ?? "";
  return { ...instanceQuery(scope), scope: workspace === "" ? "global" : "workspace" };
}

function inputsState(
  data: ExtensionInputsState | undefined,
  response: Response,
  fallback: string
): ExtensionInputsState {
  const state = responseData(data, response, fallback);
  requiredArray(state.inputs, response, fallback, "inputs");
  return {
    ...state,
    missing: state.missing ?? [],
    invalid: state.invalid ?? [],
    daemon_env: state.daemon_env ?? [],
    missing_env: state.missing_env ?? [],
    mcp_auth_servers: state.mcp_auth_servers ?? [],
  };
}

/** Declared inputs of one installed instance with their `state`. Values never leave the daemon. */
export async function getExtensionInputs(
  name: string,
  scope: ExtensionInstanceScope = {},
  signal?: AbortSignal
): Promise<ExtensionInputsState> {
  const { data, error, response } = await apiClient.GET("/api/extensions/{name}/inputs", {
    params: { path: { name }, query: inputsQuery(scope) },
    signal,
  });
  const fallback = m.extensions_failed_to_load_setup_for_name({ name }, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return inputsState(data, response, fallback);
}

/** Merges values into one instance; omitted inputs keep their current binding. */
export async function setExtensionInputs(
  name: string,
  scope: ExtensionInstanceScope,
  body: ExtensionSetInputsRequest,
  signal?: AbortSignal
): Promise<ExtensionInputsState> {
  const { data, error, response } = await apiClient.PUT("/api/extensions/{name}/inputs", {
    params: { path: { name }, query: inputsQuery(scope) },
    body,
    signal,
  });
  const fallback = m.extensions_failed_to_save_setup_for_name({ name }, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  return inputsState(data, response, fallback);
}

/** Permanently removed built-ins, in the order the daemon lists them. The list is global. */
export async function listRemovedBuiltinExtensions(
  signal?: AbortSignal
): Promise<ExtensionRemovedBuiltin[]> {
  const { data, error, response } = await apiClient.GET("/api/extensions/removed-builtins", {
    signal,
  });
  const fallback = m.extensions_failed_to_load_removed_built_ins({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const envelope = responseData(data, response, fallback);
  return requiredArray(envelope.removed, response, fallback, "removed");
}

/**
 * Restores one removed built-in at its bundled version, enabled. The daemon answers 409 with a
 * code (`extension_builtin_not_removed`, `extension_exists`) when the restore cannot proceed.
 */
export async function restoreBuiltinExtension(
  name: string,
  signal?: AbortSignal
): Promise<ExtensionRestoreResult> {
  const { data, error, response } = await apiClient.POST("/api/extensions/{name}/restore", {
    params: { path: { name } },
    signal,
  });
  const fallback = m.extensions_failed_to_restore_name({ name }, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw responseError(fallback, response, error);
  const restored = responseData(data, response, fallback);
  requiredString(restored.name, response, fallback, "name");
  return restored;
}

/** Removal selects one instance; `permanent` selects the global built-in and refuses any scope. */
export interface RemoveExtensionRequest extends ExtensionInstanceScope {
  /** Permanently removes a bundled built-in. The daemon refuses workspace or profile with it. */
  permanent?: boolean;
}

/** Remove the selected published or dev instance in its owning workspace and profile. */
export async function removeExtension(
  name: string,
  request: RemoveExtensionRequest = {},
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/extensions/{name}", {
    params: {
      path: { name },
      query: {
        ...instanceQuery(request),
        ...(request.permanent === true ? { permanent: true } : {}),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error))
    throw responseError(
      m.extensions_failed_to_remove_name({ name }, { locale: getLocale() }),
      response,
      error
    );
}
