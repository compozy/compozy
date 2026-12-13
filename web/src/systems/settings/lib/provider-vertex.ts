import type { ProviderDraft, ProviderVertexAuth, SettingsProviderVertexPayload } from "../types";

export type ProviderVertexFamily = "claude" | "gemini";

export interface ProviderVertexValidationErrors {
  unsupported?: string;
  auth?: string;
  project?: string;
  location?: string;
  credentials_file_ref?: string;
  api_key_ref?: string;
}

const ENV_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/;
const PROVIDER_VAULT_SEGMENT_PATTERN = /^[a-z0-9][a-z0-9_.-]*$/;

/**
 * Canonical native ACP family eligible for Google Vertex AI (`internal/config/provider_vertex.go`).
 * Only `acp` providers whose canonical runtime provider is `claude` or `gemini` qualify.
 */
export function providerVertexFamily(source: {
  name: string;
  harness?: string;
  runtime_provider?: string;
}): ProviderVertexFamily | null {
  const harness = source.harness?.trim() || "acp";
  if (harness !== "acp") return null;
  const raw = (source.runtime_provider?.trim() || source.name.trim()).toLowerCase();
  if (raw === "claude" || raw === "claude-code") return "claude";
  if (raw === "gemini") return "gemini";
  return null;
}

/** Reports whether a provider carries any persisted Google Vertex AI configuration. */
export function hasProviderVertexConfig(
  vertex: SettingsProviderVertexPayload | null | undefined
): vertex is SettingsProviderVertexPayload {
  if (!vertex) return false;
  return (
    (vertex.enabled !== undefined && vertex.enabled !== null) ||
    Boolean(vertex.project?.trim()) ||
    Boolean(vertex.location?.trim()) ||
    Boolean(vertex.auth?.trim()) ||
    Boolean(vertex.credentials_file_ref?.trim()) ||
    Boolean(vertex.api_key_ref?.trim())
  );
}

/**
 * Mirrors `ProviderVertexConfig.EffectiveEnabled()`: explicit `enabled` wins;
 * when omitted, any configured Vertex field activates Vertex AI.
 */
export function isProviderVertexEnabled(
  vertex: SettingsProviderVertexPayload | null | undefined
): boolean {
  if (!vertex) return false;
  if (vertex.enabled !== undefined && vertex.enabled !== null) {
    return vertex.enabled;
  }
  return Boolean(
    vertex.project?.trim() ||
    vertex.location?.trim() ||
    vertex.auth?.trim() ||
    vertex.credentials_file_ref?.trim() ||
    vertex.api_key_ref?.trim()
  );
}

/**
 * Mirrors `ProviderVertexConfig.EffectiveAuth()`: omitted auth defaults to
 * `api_key` when `api_key_ref` is set alone, otherwise `adc`.
 */
export function effectiveProviderVertexAuth(
  vertex: SettingsProviderVertexPayload | null | undefined
): ProviderVertexAuth {
  if (!vertex) return "adc";
  const auth = vertex.auth?.trim();
  if (auth === "api_key") return "api_key";
  if (auth === "adc") return "adc";
  if (vertex.api_key_ref?.trim() && !vertex.credentials_file_ref?.trim()) {
    return "api_key";
  }
  return "adc";
}

/** Mirrors `validateVertexIdentifier`: non-empty values reject whitespace and control characters. */
export function isValidVertexIdentifier(value: string): boolean {
  const trimmed = value.trim();
  for (let index = 0; index < trimmed.length; index += 1) {
    const code = trimmed.charCodeAt(index);
    if (code <= 0x20 || code === 0x7f) return false;
  }
  return true;
}

/**
 * Mirrors `validProviderSecretRef`: accepts `env:VAR` or `vault:providers/<provider>/<slot>`.
 * Plaintext secrets and other vault namespaces are rejected.
 */
export function isValidProviderSecretRef(ref: string): boolean {
  const normalized = ref.trim();
  if (!normalized) return false;
  if (normalized.startsWith("env:")) {
    return ENV_NAME_PATTERN.test(normalized.slice("env:".length).trim());
  }
  if (!normalized.startsWith("vault:providers/")) return false;
  const segments = normalized.slice("vault:providers/".length).split("/");
  if (segments.length < 2) return false;
  return segments.every(segment => PROVIDER_VAULT_SEGMENT_PATTERN.test(segment));
}

/**
 * Client-side validation mirroring `validateProviderVertex` in `internal/config/provider_vertex.go`.
 * Untouched or disabled Vertex configurations do not block unrelated provider edits.
 */
export function validateProviderVertexDraft(draft: ProviderDraft): ProviderVertexValidationErrors {
  if (!draft.vertex_enabled) return {};

  const errors: ProviderVertexValidationErrors = {};
  const family = providerVertexFamily(draft);
  if (!family) {
    const harness = draft.harness.trim() || "acp";
    errors.unsupported =
      harness !== "acp"
        ? "Google Vertex AI requires the acp harness."
        : "Google Vertex AI is supported only for Claude and Gemini providers.";
  }

  const project = draft.vertex_project.trim();
  const location = draft.vertex_location.trim();
  if (project && !isValidVertexIdentifier(project)) {
    errors.project = "Project ID cannot contain spaces or control characters.";
  }
  if (location && !isValidVertexIdentifier(location)) {
    errors.location = "Location cannot contain spaces or control characters.";
  }

  if (draft.vertex_auth === "adc") {
    if (!project) errors.project = "Project ID is required for ADC.";
    if (!location) errors.location = "Location is required for ADC.";
    const credentialsRef = draft.vertex_credentials_file_ref.trim();
    if (credentialsRef && !isValidProviderSecretRef(credentialsRef)) {
      errors.credentials_file_ref = "Use env:VAR or vault:providers/<provider>/<slot>.";
    }
  } else if (draft.vertex_auth === "api_key") {
    if (family === "claude") {
      errors.auth = "Claude on Google Vertex AI requires ADC.";
    }
    const apiKeyRef = draft.vertex_api_key_ref.trim();
    if (!apiKeyRef) {
      errors.api_key_ref = "API key ref is required for Express Mode.";
    } else if (!isValidProviderSecretRef(apiKeyRef)) {
      errors.api_key_ref = "Use env:VAR or vault:providers/<provider>/<slot>.";
    }
  } else {
    errors.auth = "Choose ADC or Express Mode API key.";
  }

  return errors;
}

export function providerVertexDraftIsValid(draft: ProviderDraft): boolean {
  return Object.keys(validateProviderVertexDraft(draft)).length === 0;
}

/**
 * Builds the wire `vertex` payload for `PUT /api/settings/providers/{name}`.
 *
 * Returns `undefined` when the operator did not touch Vertex fields so the server
 * preserves any existing Vertex configuration. When disabled after editing, sends
 * `enabled: false` alongside valid saved fields so turning Vertex off preserves them.
 */
export function providerVertexPayloadFromDraft(
  draft: ProviderDraft
): SettingsProviderVertexPayload | undefined {
  if (!draft.vertex_dirty) return undefined;

  const project = draft.vertex_project.trim();
  const location = draft.vertex_location.trim();
  const credentialsRef = draft.vertex_credentials_file_ref.trim();
  const apiKeyRef = draft.vertex_api_key_ref.trim();

  const payload: SettingsProviderVertexPayload = {
    enabled: draft.vertex_enabled,
  };

  const validProject = project && isValidVertexIdentifier(project) ? project : "";
  const validLocation = location && isValidVertexIdentifier(location) ? location : "";
  const validCredentialsRef =
    draft.vertex_auth === "adc" && credentialsRef && isValidProviderSecretRef(credentialsRef)
      ? credentialsRef
      : "";
  const validApiKeyRef =
    draft.vertex_auth === "api_key" && apiKeyRef && isValidProviderSecretRef(apiKeyRef)
      ? apiKeyRef
      : "";

  const hasSavedFields = Boolean(
    validProject || validLocation || validCredentialsRef || validApiKeyRef
  );
  if (draft.vertex_enabled || hasSavedFields) {
    payload.auth = draft.vertex_auth;
  }
  if (validProject) payload.project = validProject;
  if (validLocation) payload.location = validLocation;
  if (validCredentialsRef) payload.credentials_file_ref = validCredentialsRef;
  if (validApiKeyRef) payload.api_key_ref = validApiKeyRef;

  return payload;
}
