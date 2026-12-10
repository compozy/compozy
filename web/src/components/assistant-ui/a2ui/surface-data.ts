import type { SurfaceComponent } from "@/systems/session/lib/surface-payload";

/** A `{"@path": "/json/pointer"}` data binding. Function calls (`@call`) are not part of v1. */
export interface DataBinding {
  "@path": string;
}

/** True when a prop carries a data binding instead of a literal. */
export function isDataBinding(value: unknown): value is DataBinding {
  return isRecord(value) && typeof value["@path"] === "string" && Object.keys(value).length === 1;
}

/** Reads the value at a JSON Pointer, returning undefined for a missing path. */
export function readPointer(model: unknown, pointer: string): unknown {
  const parts = pointerParts(pointer);
  if (parts === null) return undefined;
  let current: unknown = model;
  for (const part of parts) {
    if (Array.isArray(current)) {
      const index = Number(part);
      if (!Number.isInteger(index) || index < 0 || index >= current.length) return undefined;
      current = current[index];
      continue;
    }
    if (isRecord(current)) {
      current = current[part];
      continue;
    }
    return undefined;
  }
  return current;
}

/** Writes value at a JSON Pointer and returns a new model (never mutates the input). */
export function writePointer(model: unknown, pointer: string, value: unknown): unknown {
  const parts = pointerParts(pointer);
  if (parts === null || parts.length === 0) return value;
  const [head, ...rest] = parts;
  const container = isRecord(model) ? model : Array.isArray(model) ? model : undefined;
  if (Array.isArray(container)) {
    const index = Number(head);
    if (!Number.isInteger(index) || index < 0) return model;
    const next = [...container];
    if (rest.length === 0) {
      next[index] = value;
    } else {
      next[index] = writePointer(next[index], `/${rest.join("/")}`, value);
    }
    return next;
  }
  const source = isRecord(container) ? container : {};
  return {
    ...source,
    [head]: rest.length === 0 ? value : writePointer(source[head], `/${rest.join("/")}`, value),
  };
}

/** Resolves a literal or binding against the data model. */
export function resolveValue(value: unknown, model: unknown): unknown {
  if (isDataBinding(value)) return readPointer(model, value["@path"]);
  return value;
}

/** Resolves a prop that may be bound to a string. */
export function resolveString(value: unknown, model: unknown, fallback = ""): string {
  const resolved = resolveValue(value, model);
  if (typeof resolved === "string") return resolved;
  if (typeof resolved === "number" || typeof resolved === "boolean") return String(resolved);
  return fallback;
}

/** Resolves a prop that may be bound to a number. */
export function resolveNumber(value: unknown, model: unknown, fallback = 0): number {
  const resolved = resolveValue(value, model);
  if (typeof resolved === "number" && Number.isFinite(resolved)) return resolved;
  if (typeof resolved === "string" && resolved.trim() !== "" && Number.isFinite(Number(resolved))) {
    return Number(resolved);
  }
  return fallback;
}

/** Resolves a prop that may be bound to a boolean. */
export function resolveBoolean(value: unknown, model: unknown, fallback = false): boolean {
  const resolved = resolveValue(value, model);
  if (typeof resolved === "boolean") return resolved;
  return fallback;
}

/** Resolves a prop that may be bound to a list of strings. */
export function resolveStringList(value: unknown, model: unknown): string[] {
  const resolved = resolveValue(value, model);
  return Array.isArray(resolved)
    ? resolved.filter((item): item is string => typeof item === "string")
    : [];
}

/** Resolves an action context object, keeping literals and dereferencing bindings. */
export function resolveContext(context: unknown, model: unknown): Record<string, unknown> {
  if (!isRecord(context)) return {};
  const resolved: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(context)) {
    resolved[key] = resolveValue(value, model);
  }
  return resolved;
}

/** Resolves a child list into stable render refs: a static id list or a template. */
export interface ChildRef {
  id: string;
  key: string;
}

export function childRefs(
  value: SurfaceComponent["children"] | SurfaceComponent["child"],
  model: unknown
): ChildRef[] {
  if (typeof value === "string") return [{ id: value, key: value }];
  if (Array.isArray(value)) {
    return value
      .filter((item): item is string => typeof item === "string")
      .map(id => ({ id, key: id }));
  }
  if (isRecord(value) && typeof value.componentId === "string" && typeof value.path === "string") {
    const items = readPointer(model, value.path);
    const count = Array.isArray(items) ? items.length : 0;
    return Array.from({ length: Math.max(1, count) }, (_, slot) => ({
      id: value.componentId as string,
      key: `${value.componentId}:${value.path}#${slot}`,
    }));
  }
  return [];
}

function pointerParts(pointer: string): string[] | null {
  const trimmed = pointer.trim();
  if (trimmed === "" || trimmed === "/") return [];
  if (!trimmed.startsWith("/")) return null;
  return trimmed
    .slice(1)
    .split("/")
    .map(part => part.replaceAll("~1", "/").replaceAll("~0", "~"));
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
