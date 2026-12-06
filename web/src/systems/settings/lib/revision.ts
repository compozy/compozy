export const SETTINGS_STALE_ERROR_CODE = "settings_stale";

export interface SettingsStaleError extends Error {
  readonly status: 409;
  readonly code: typeof SETTINGS_STALE_ERROR_CODE;
  readonly currentRevision?: string;
}

/** True when a settings save was rejected with 409 settings_stale. */
export function isSettingsStaleError(error: unknown): error is SettingsStaleError {
  return (
    error instanceof Error &&
    Reflect.get(error, "status") === 409 &&
    Reflect.get(error, "code") === SETTINGS_STALE_ERROR_CODE
  );
}

/** Extracts the server's current revision from a stale conflict error, if reported. */
export function staleErrorCurrentRevision(error: unknown): string | undefined {
  if (!isSettingsStaleError(error)) return undefined;
  const revision = Reflect.get(error, "currentRevision");
  return typeof revision === "string" && revision.trim() !== "" ? revision.trim() : undefined;
}

/** Attaches expected_revision when the loaded section reported a revision token. */
export function withExpectedRevision<T extends object>(
  body: T,
  revision: string | undefined
): T & { expected_revision?: string } {
  const trimmed = revision?.trim();
  return trimmed ? { ...body, expected_revision: trimmed } : { ...body };
}

/** Attaches camelCase expectedRevision when a revision token is present. */
export function withExpectedRevisionOption<T extends object>(
  body: T,
  revision: string | undefined
): T & { expectedRevision?: string } {
  const trimmed = revision?.trim();
  return trimmed ? { ...body, expectedRevision: trimmed } : { ...body };
}

/**
 * Picks the freshest revision after a conflict-recovery refetch.
 * When the refetch fails, Query still exposes the stale cached `data`, so
 * fall back to the 409 conflict's reported `currentRevision` first.
 */
export function resolveRefetchedRevision(
  result: { data?: { revision?: string }; isError?: boolean },
  fallbackRevision: string | undefined,
  envelopeRevision: string | undefined
): string | undefined {
  const freshRevision = result.isError ? undefined : result.data?.revision?.trim();
  return freshRevision || fallbackRevision?.trim() || envelopeRevision?.trim() || undefined;
}
