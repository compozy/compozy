import { isRecord } from "../internal/records";

/** The daemon appends its classification to the text of a provider failure. */
const CLASSIFICATION = /(?:^|;\s*)provider_failure_kind=(?<kind>[a-z_]+)/u;
/** The message of a JSON-RPC error that says nothing about its cause. */
const GENERIC_MESSAGE = "Internal error";

/** Codex error codes in events that an older daemon stored without a classification. */
const KIND_BY_CODEX_ERROR = new Map([
  ["modelNotFound", "invalid_model"],
  ["cyberPolicy", "content_policy"],
  ["misalignmentPolicyViolation", "content_policy"],
  ["serverOverloaded", "transient"],
  ["usageLimitExceeded", "rate_limited"],
]);

export interface ProviderFailureText {
  /** What the provider said. Null when the text only says that the request failed. */
  detail: string | null;
  /** The failure kind of the daemon, for example `invalid_model`. Null when it is unknown. */
  kind: string | null;
}

function trimmed(value: unknown): string | null {
  return typeof value === "string" && value.trim() ? value.trim() : null;
}

function jsonRecord(text: string): Record<string, unknown> | null {
  try {
    const parsed: unknown = JSON.parse(text);
    return isRecord(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

function codexErrorKind(value: unknown): string | null {
  const code = isRecord(value) ? Object.keys(value)[0] : value;
  return typeof code === "string" ? (KIND_BY_CODEX_ERROR.get(code) ?? null) : null;
}

/** Reads the cause from an error text: plain text, a JSON-RPC error, or both with a classification. */
export function parseProviderFailure(text: string | null | undefined): ProviderFailureText {
  const source = trimmed(text) ?? "";
  const classification = CLASSIFICATION.exec(source);
  const kind = classification?.groups?.kind ?? null;
  const body = classification ? source.slice(0, classification.index).trim() : source;
  const error = jsonRecord(body);
  if (!error) return { detail: trimmed(body), kind };

  const data = isRecord(error.data) ? error.data : {};
  const message = trimmed(error.message);
  const detail =
    trimmed(data.error) ??
    trimmed(data.details) ??
    trimmed(message === GENERIC_MESSAGE ? "" : message?.replace(`${GENERIC_MESSAGE}: `, "")) ??
    (message ? null : body);
  return { detail, kind: kind ?? codexErrorKind(data.codexErrorInfo) };
}
