import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
/**
 * The RFC 6902 subset that the daemon accepts for programmable views and session panels
 * (`add`, `remove`, `replace`, `test`). Shared by the command palette, session panels, and live transcript
 * components. The input document stays unchanged: the result is a patched copy.
 */
export interface JSONPatchOperation {
  op: string;
  path: string;
  value?: unknown;
}

type JSONContainer = unknown[] | Record<string, unknown>;

/** Applies `ops` in order to a copy of `document`. Throws on the first invalid operation. */
export function applyJSONPatch(
  document: unknown,
  ops: readonly JSONPatchOperation[],
  locale: Locale = getLocale()
): unknown {
  let result: unknown = structuredClone(document);
  for (const operation of ops) {
    result = applyOperation(result, operation.op, operation.path, operation.value, locale);
  }
  return result;
}

function applyOperation(
  document: unknown,
  op: string,
  pointer: string,
  value: unknown,
  locale: Locale = getLocale()
): unknown {
  const path = parsePointer(pointer, locale);
  if (op === "test") {
    if (!sameJSON(readAt(document, path, locale), value))
      throw new Error(m.web_core_view_patch_test_failed({}, { locale }));
    return document;
  }
  if (path.length === 0) {
    if (op === "remove") return null;
    if (op === "add" || op === "replace") return structuredClone(value);
    throw new Error(m.web_core_unsupported_view_patch_operation_op({ op }, { locale }));
  }
  const { parent, key } = parentAt(document, path, locale);
  if (Array.isArray(parent)) {
    const index = arrayIndex(key, parent.length, op === "add", locale);
    if (op === "add") parent.splice(index, 0, structuredClone(value));
    else if (op === "remove") parent.splice(index, 1);
    else if (op === "replace") parent[index] = structuredClone(value);
    else throw new Error(m.web_core_unsupported_view_patch_operation_op({ op }, { locale }));
    return document;
  }
  if (!isRecord(parent))
    throw new Error(m.web_core_view_patch_target_is_not_a_container({}, { locale }));
  if (op === "remove") {
    if (!(key in parent))
      throw new Error(m.web_core_view_patch_member_does_not_exist_key({ key }, { locale }));
    delete parent[key];
  } else if (op === "add" || op === "replace") {
    if (op === "replace" && !(key in parent)) {
      throw new Error(m.web_core_view_patch_member_does_not_exist_key({ key }, { locale }));
    }
    parent[key] = structuredClone(value);
  } else {
    throw new Error(m.web_core_unsupported_view_patch_operation_op({ op }, { locale }));
  }
  return document;
}

function readAt(document: unknown, path: readonly string[], locale: Locale = getLocale()): unknown {
  let current = document;
  for (const key of path) {
    if (Array.isArray(current)) current = current[arrayIndex(key, current.length, false, locale)];
    else if (isRecord(current) && key in current) current = current[key];
    else throw new Error(m.web_core_view_patch_member_does_not_exist_key({ key }, { locale }));
  }
  return current;
}

function parentAt(
  document: unknown,
  path: readonly string[],
  locale: Locale = getLocale()
): { parent: JSONContainer; key: string } {
  const parent = readAt(document, path.slice(0, -1), locale);
  if (!Array.isArray(parent) && !isRecord(parent)) {
    throw new Error(m.web_core_view_patch_target_is_not_a_container({}, { locale }));
  }
  return { parent, key: path.at(-1)! };
}

function parsePointer(pointer: string, locale: Locale = getLocale()): string[] {
  if (pointer === "") return [];
  if (!pointer.startsWith("/"))
    throw new Error(m.web_core_view_patch_path_is_not_a_json_pointer({}, { locale }));
  return pointer
    .slice(1)
    .split("/")
    .map(part => part.replaceAll("~1", "/").replaceAll("~0", "~"));
}

function arrayIndex(
  segment: string,
  length: number,
  allowAppend: boolean,
  locale: Locale = getLocale()
): number {
  if (allowAppend && segment === "-") return length;
  const index = Number(segment);
  if (!Number.isInteger(index) || index < 0 || index >= length + (allowAppend ? 1 : 0)) {
    throw new Error(m.web_core_invalid_view_patch_array_index_segment({ segment }, { locale }));
  }
  return index;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/** RFC 6902 object equality is member-order independent. */
export function sameJSON(left: unknown, right: unknown): boolean {
  if (Object.is(left, right)) return true;
  if (left === null || right === null) return left === right;
  if (typeof left !== typeof right) return false;
  if (typeof left !== "object" || typeof right !== "object") return left === right;
  if (Array.isArray(left) || Array.isArray(right)) {
    if (!Array.isArray(left) || !Array.isArray(right) || left.length !== right.length) {
      return false;
    }
    return left.every((item, index) => sameJSON(item, right[index]));
  }
  const leftKeys = Object.keys(left);
  const rightRecord = right as Record<string, unknown>;
  const leftRecord = left as Record<string, unknown>;
  if (leftKeys.length !== Object.keys(rightRecord).length) return false;
  return leftKeys.every(key =>
    Object.hasOwn(rightRecord, key) ? sameJSON(leftRecord[key], rightRecord[key]) : false
  );
}
