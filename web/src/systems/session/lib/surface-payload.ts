/** One declarative component of a projected A2UI surface. Props live at the top level. */
export interface SurfaceComponent {
  id: string;
  component: string;
  [prop: string]: unknown;
}

/** The `data-compozy-surface` part body the daemon projects. */
export interface SurfacePayload {
  surface_id: string;
  revision: number;
  catalog_id?: string;
  /** Names one creation of the surface id; a recreated surface gets a new one. */
  instance?: string;
  components?: SurfaceComponent[];
  data_model?: unknown;
  deleted?: boolean;
  truncated?: boolean;
  marker?: string;
}

/** True when a part carries a projected surface. */
export function isSurfacePayload(value: unknown): value is SurfacePayload {
  if (!isRecord(value)) return false;
  return (
    typeof value.surface_id === "string" &&
    value.surface_id.length > 0 &&
    typeof value.revision === "number" &&
    Number.isFinite(value.revision) &&
    (value.catalog_id === undefined || typeof value.catalog_id === "string") &&
    (value.instance === undefined || typeof value.instance === "string") &&
    (value.components === undefined ||
      (Array.isArray(value.components) && value.components.every(isSurfaceComponent))) &&
    (value.deleted === undefined || typeof value.deleted === "boolean") &&
    (value.truncated === undefined || typeof value.truncated === "boolean") &&
    (value.marker === undefined || typeof value.marker === "string")
  );
}

function isSurfaceComponent(value: unknown): value is SurfaceComponent {
  return isRecord(value) && typeof value.id === "string" && typeof value.component === "string";
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
