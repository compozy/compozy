import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
/**
 * The RFC 6902 subset that the daemon accepts for programmable views and session panels
 * (`add`, `remove`, `replace`, `test`). Shared by the command palette, session panels, and live transcript
 * components. The input document stays unchanged: the result copies only the containers on each
 * patched path and shares every other branch, so untouched blocks keep their identity.
 */
export interface JSONPatchOperation {
  op: string;
  path: string;
  value?: unknown;
}

type JSONContainer = unknown[] | Record<string, unknown>;
/** The containers this patch already copied, so a batch copies each one once. */
type OwnedContainers = WeakSet<JSONContainer>;

/**
 * Applies `ops` in order over `document`. Throws on the first invalid operation. The result shares
 * untouched branches with `document` and with the operation values, so treat it as read-only.
 */
export function applyJSONPatch(
  document: unknown,
  ops: readonly JSONPatchOperation[],
  locale: Locale = getLocale()
): unknown {
  const owned: OwnedContainers = new WeakSet();
  let result = document;
  for (const operation of ops) {
    result = applyOperation(result, operation, owned, locale);
  }
  return result;
}

function applyOperation(
  document: unknown,
  { op, path: pointer, value }: JSONPatchOperation,
  owned: OwnedContainers,
  locale: Locale
): unknown {
  const path = parsePointer(pointer, locale);
  if (op === "test") {
    if (!sameJSON(readAt(document, path, locale), value))
      throw new Error(m.web_core_view_patch_test_failed({}, { locale }));
    return document;
  }
  if (path.length === 0) {
    if (op === "remove") return null;
    if (op === "add" || op === "replace") return value;
    throw new Error(m.web_core_unsupported_view_patch_operation_op({ op }, { locale }));
  }
  const { root, parent, key } = writableParentAt(document, path, owned, locale);
  if (Array.isArray(parent)) {
    const index = arrayIndex(key, parent.length, op === "add", locale);
    if (op === "add") parent.splice(index, 0, value);
    else if (op === "remove") parent.splice(index, 1);
    else if (op === "replace") parent[index] = value;
    else throw new Error(m.web_core_unsupported_view_patch_operation_op({ op }, { locale }));
    return root;
  }
  if (op === "remove") {
    if (!(key in parent))
      throw new Error(m.web_core_view_patch_member_does_not_exist_key({ key }, { locale }));
    delete parent[key];
  } else if (op === "add" || op === "replace") {
    if (op === "replace" && !(key in parent)) {
      throw new Error(m.web_core_view_patch_member_does_not_exist_key({ key }, { locale }));
    }
    parent[key] = value;
  } else {
    throw new Error(m.web_core_unsupported_view_patch_operation_op({ op }, { locale }));
  }
  return root;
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

/** Resolves the target's parent, then copies each container from the root to it at most once. */
function writableParentAt(
  document: unknown,
  path: readonly string[],
  owned: OwnedContainers,
  locale: Locale
): { root: JSONContainer; parent: JSONContainer; key: string } {
  const parentPath = path.slice(0, -1);
  if (!isContainer(readAt(document, parentPath, locale)) || !isContainer(document)) {
    throw new Error(m.web_core_view_patch_target_is_not_a_container({}, { locale }));
  }
  const root = writable(document, owned);
  let parent = root;
  for (const segment of parentPath) {
    const container = parent as Record<string, JSONContainer>;
    const member = Array.isArray(parent)
      ? String(arrayIndex(segment, parent.length, false, locale))
      : segment;
    const child = writable(container[member]!, owned);
    container[member] = child;
    parent = child;
  }
  return { root, parent, key: path.at(-1)! };
}

function writable(container: JSONContainer, owned: OwnedContainers): JSONContainer {
  if (owned.has(container)) return container;
  const copy = Array.isArray(container) ? [...container] : { ...container };
  owned.add(copy);
  return copy;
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

function isContainer(value: unknown): value is JSONContainer {
  return Array.isArray(value) || isRecord(value);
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
