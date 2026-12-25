import { getLocale } from "@compozy/i18n";
import { apiErrorMessage } from "@/lib/api-client";
import { localizedCommandReason } from "../lib/cmd-palette-core-labels";

export type CmdPaletteApiErrorKind = "daemon" | "malformed_response" | "transport";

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

export function responseError(
  fallback: string,
  response: Response,
  error: unknown
): CmdPaletteApiError {
  const metadata = daemonErrorMetadata(error);
  // An unavailable command has a `reason` and no `message`. The reason says more than the code.
  const daemonMessage =
    metadata.reason && !errorString(error, "message")
      ? localizedCommandReason(metadata.reason, getLocale())
      : apiErrorMessage(error);
  return new CmdPaletteApiError(
    daemonMessage ?? `${fallback} (${response.status})`,
    response.status,
    daemonMessage === undefined ? "transport" : "daemon",
    metadata
  );
}
