import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import {
  apiErrorMessage,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type { OperationResponse } from "@/lib/api-contract";

type SettingsUpdateSkillsBadRequest = OperationResponse<"updateSettingsSkills", 400>;

/** Structured source-validation detail generated from the settings operation. */
export type SettingsErrorDetail = Extract<
  SettingsUpdateSkillsBadRequest,
  { error: object }
>["error"];

export class SettingsApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly detail?: SettingsErrorDetail,
    public readonly code?: string,
    public readonly currentRevision?: string
  ) {
    super(message);
    this.name = "SettingsApiError";
  }
}

export function settingsApiErrorFromResponse(
  fallbackMessage: string,
  response: Response,
  error: unknown,
  detail?: SettingsErrorDetail
): SettingsApiError {
  const rawCode = error != null && typeof error === "object" ? Reflect.get(error, "code") : null;
  const code = typeof rawCode === "string" && rawCode !== "" ? rawCode : detail?.code;
  const rawCurrentRevision =
    error != null && typeof error === "object" ? Reflect.get(error, "current_revision") : null;
  const currentRevision =
    typeof rawCurrentRevision === "string" && rawCurrentRevision !== ""
      ? rawCurrentRevision
      : undefined;
  return new SettingsApiError(
    detail?.message ?? defaultApiErrorMessage(fallbackMessage, response, error),
    response.status,
    detail,
    code,
    currentRevision
  );
}

/** The body of a typed response, or the settings error that explains its failure. */
export function unwrapSettingsResponse<T>(
  result: { data?: T; error?: unknown; response: Response },
  message: string
): T {
  if (apiRequestFailed(result.response, result.error)) {
    throw settingsApiErrorFromResponse(message, result.response, result.error);
  }
  return requireResponseData(result.data, result.response, message);
}

/** A rejected fetch has no HTTP status; retain its cause and leave cancellation intact. */
export function throwSettingsSaveTransportError(error: unknown): never {
  if (!(error instanceof TypeError)) throw error;
  const failure = new SettingsApiError(
    m.settings_forms_couldnt_save_settings_check_the_connection_to_compozyos(
      {},
      { locale: getLocale() }
    ),
    0
  );
  failure.cause = error;
  throw failure;
}

/**
 * Reads the `{error: {code, message, …}}` body the source-validation failures
 * use. The generic `{error: "text"}` branch has no source code and returns
 * undefined, so callers use the standard settings error formatter.
 */
export function settingsErrorDetail(error: unknown): SettingsErrorDetail | undefined {
  if (error == null || typeof error !== "object") return undefined;
  const body = Reflect.get(error, "error");
  if (body == null || typeof body !== "object") return undefined;
  const code = Reflect.get(body, "code");
  const message = Reflect.get(body, "message");
  if (typeof code !== "string" || typeof message !== "string") return undefined;
  const valid = Reflect.get(body, "valid");
  const suggestion = Reflect.get(body, "suggestion");
  const field = Reflect.get(body, "field");
  const path = Reflect.get(body, "path");
  const existingSource = Reflect.get(body, "existing_source");
  return {
    code,
    message: apiErrorMessage(error) ?? message,
    ...(Array.isArray(valid) ? { valid: valid.filter(item => typeof item === "string") } : {}),
    ...(typeof suggestion === "string" ? { suggestion } : {}),
    ...(typeof field === "string" ? { field } : {}),
    ...(typeof path === "string" ? { path } : {}),
    ...(typeof existingSource === "string" ? { existing_source: existingSource } : {}),
  };
}

export function normalizeOptionalText(value?: string | null): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return trimmed === "" ? undefined : trimmed;
}
