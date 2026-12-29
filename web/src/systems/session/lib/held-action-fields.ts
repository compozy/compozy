import { permissionFieldLabel } from "@compozy/client-core";
import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";

type Declaration = NonNullable<ComponentToolApprovalStatus["editable"]>[number];

export interface ActionField {
  path: string;
  label: string;
  value: string;
  kind?: string;
  list?: boolean;
}

export function actionText(value: unknown): string {
  return typeof value === "string" ? value : (JSON.stringify(value, null, 2) ?? "");
}

// Descend only into branches with declared fields. Keep every other argument visible.
export function actionFields({ input, editable }: ComponentToolApprovalStatus): ActionField[] {
  if (!editable?.length || !input || typeof input !== "object") return [];
  const fields: ActionField[] = [];
  const declarations = new Map<string, Declaration>();
  const branches = new Set<string>();
  for (const field of editable) {
    if (!declarations.has(field.path)) declarations.set(field.path, field);
    // Escaped slashes use ~1, so only literal slashes separate pointer tokens.
    for (
      let end = field.path.lastIndexOf("/");
      end > 0;
      end = field.path.lastIndexOf("/", end - 1)
    ) {
      branches.add(field.path.slice(0, end));
    }
  }
  function visit(parent: object, prefix: string) {
    for (const [key, value] of Object.entries(parent as Record<string, unknown>)) {
      const path = prefix + "/" + key.replaceAll("~", "~0").replaceAll("/", "~1");
      const field = declarations.get(path);
      const list =
        field?.kind === "email_list" &&
        Array.isArray(value) &&
        value.every(item => typeof item === "string")
          ? value
          : undefined;
      if (field && (list || typeof value === "string")) {
        fields.push({
          ...field,
          list: Boolean(list),
          value: list ? list.join("\n") : actionText(value),
        });
        continue;
      }
      if (branches.has(path) && value && typeof value === "object" && Object.keys(value).length) {
        visit(value, path);
      } else {
        fields.push({
          path,
          label: prefix ? path : permissionFieldLabel(key),
          value: actionText(value),
        });
      }
    }
  }
  visit(input, "");
  return fields;
}

export function changedFields(fields: ActionField[], edits: Record<string, string>) {
  const changes: Record<string, string | string[]> = {};
  for (const { path, kind, value, list } of fields) {
    const next = edits[path];
    if (!kind || next === undefined || next === value) continue;
    if (!list) {
      changes[path] = next;
      continue;
    }
    const addresses = recipientLines(next);
    if (addresses.join("\n") !== recipientLines(value).join("\n")) changes[path] = addresses;
  }
  return changes;
}

function recipientLines(text: string) {
  return text
    .split("\n")
    .map(line => line.trim())
    .filter(Boolean);
}
