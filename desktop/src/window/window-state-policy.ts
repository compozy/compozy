export interface Rectangle {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export interface PersistedWindowState extends Rectangle {
  readonly maximized: boolean;
  readonly display_id?: number;
  readonly scale_factor?: number;
  readonly fullscreen?: boolean;
}

function finiteInteger(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? Math.round(value) : null;
}

export function parseWindowState(value: unknown): PersistedWindowState | null {
  if (!value || typeof value !== "object") return null;
  const record = value as Record<string, unknown>;
  const x = finiteInteger(record.x);
  const y = finiteInteger(record.y);
  const width = finiteInteger(record.width);
  const height = finiteInteger(record.height);
  if (
    x === null ||
    y === null ||
    width === null ||
    height === null ||
    typeof record.maximized !== "boolean"
  ) {
    return null;
  }
  const id = finiteInteger(record.display_id);
  const scale = record.scale_factor;
  return {
    x,
    y,
    width,
    height,
    maximized: record.maximized,
    ...(id !== null ? { display_id: id } : {}),
    ...(typeof scale === "number" && Number.isFinite(scale) && scale > 0
      ? { scale_factor: scale }
      : {}),
    ...(typeof record.fullscreen === "boolean" ? { fullscreen: record.fullscreen } : {}),
  };
}
