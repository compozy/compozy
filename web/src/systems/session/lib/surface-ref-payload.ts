/** A parent-side reference to a hosted child session's surface. */
export interface SurfaceRefPayload {
  child_session_id: string;
  surface_id: string;
  revision: number;
  catalog_id?: string;
  deleted?: boolean;
}

/** True when a part carries a projected surface reference. */
export function isSurfaceRefPayload(value: unknown): value is SurfaceRefPayload {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return false;
  const record = value as Record<string, unknown>;
  return (
    typeof record.child_session_id === "string" &&
    record.child_session_id.length > 0 &&
    typeof record.surface_id === "string" &&
    record.surface_id.length > 0 &&
    typeof record.revision === "number" &&
    Number.isFinite(record.revision) &&
    (record.catalog_id === undefined || typeof record.catalog_id === "string") &&
    (record.deleted === undefined || typeof record.deleted === "boolean")
  );
}
