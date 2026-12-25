import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { isLoopEntityKind, type LoopEntityKind } from "./loop-input-kinds";

export type LoopRequestFieldControl =
  | { kind: "text" }
  | { kind: "number" }
  | { kind: "integer" }
  | { kind: "boolean" }
  | { kind: "json" }
  | { kind: "entity"; entityKind: LoopEntityKind }
  | { kind: "entity-list"; entityKind: LoopEntityKind }
  | { kind: "select"; options: readonly LoopRequestSelectOption[] };

export interface LoopRequestSelectOption {
  token: string;
  label: string;
  value: unknown;
}

export interface LoopRequestField {
  name: string;
  required: boolean;
  description: string;
  control: LoopRequestFieldControl;
}

export interface LoopRequestPayloadCheck {
  ok: boolean;

  errors: Record<string, string>;

  payload?: Record<string, unknown>;
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function stringList(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((entry): entry is string => typeof entry === "string");
}

function optionLabel(value: unknown): string {
  if (typeof value === "string") return value === "" ? '""' : value;
  return JSON.stringify(value) ?? String(value);
}

function selectControl(values: readonly unknown[]): LoopRequestFieldControl {
  return {
    kind: "select",
    options: values.map((value, index) => ({
      token: `option-${index}`,
      label: optionLabel(value),
      value,
    })),
  };
}

const COMPOSITION_KEYS = ["allOf", "anyOf", "oneOf"] as const;

function childSchemas(schema: Record<string, unknown>): Record<string, unknown>[] {
  return COMPOSITION_KEYS.flatMap(key =>
    Array.isArray(schema[key])
      ? schema[key].flatMap(value => {
          const child = asRecord(value);
          return child ? [child] : [];
        })
      : []
  );
}

function entityKindForSchema(schema: Record<string, unknown>): LoopEntityKind | null {
  if (schema.type === "string" && isLoopEntityKind(schema["x-compozy-kind"])) {
    return schema["x-compozy-kind"];
  }
  const kinds = new Set(
    childSchemas(schema)
      .map(entityKindForSchema)
      .filter((kind): kind is LoopEntityKind => kind !== null)
  );
  return kinds.size === 1 ? [...kinds][0] : null;
}

function fieldControl(schema: Record<string, unknown>): LoopRequestFieldControl {
  if (Array.isArray(schema.enum)) {
    return selectControl(schema.enum);
  }
  if (Object.hasOwn(schema, "const")) {
    return selectControl([schema.const]);
  }
  const entityKind = entityKindForSchema(schema);
  if (entityKind) {
    return { kind: "entity", entityKind };
  }
  if (schema.type === "array") {
    const itemKind = entityKindForSchema(asRecord(schema.items) ?? {});
    if (itemKind) return { kind: "entity-list", entityKind: itemKind };
  }
  if (schema.oneOf !== undefined || schema.anyOf !== undefined || schema.allOf !== undefined) {
    return { kind: "json" };
  }
  switch (schema.type) {
    case "string":
      return { kind: "text" };
    case "number":
      return { kind: "number" };
    case "integer":
      return { kind: "integer" };
    case "boolean":
      return { kind: "boolean" };
    default:
      return { kind: "json" };
  }
}

export function loopRequestFields(schema: unknown): LoopRequestField[] {
  const record = asRecord(schema);
  if (!record) return [];
  return collectRequestFields(record, "", true);
}

function schemaContainsEntityField(schema: Record<string, unknown>): boolean {
  if (entityKindForSchema(schema)) return true;
  if (schema.type === "array" && schemaContainsEntityField(asRecord(schema.items) ?? {}))
    return true;
  const properties = asRecord(schema.properties);
  if (
    properties &&
    Object.values(properties).some(value => schemaContainsEntityField(asRecord(value) ?? {}))
  ) {
    return true;
  }
  return childSchemas(schema).some(schemaContainsEntityField);
}

interface ObjectShape {
  properties: Record<string, unknown>;
  required: Set<string>;
}

function objectShape(schema: Record<string, unknown>): ObjectShape {
  const properties: Record<string, unknown> = { ...asRecord(schema.properties) };
  const required = new Set(stringList(schema.required));
  for (const child of childSchemas(schema)) {
    const shape = objectShape(child);
    for (const [name, property] of Object.entries(shape.properties)) {
      properties[name] ??= property;
    }
    for (const name of shape.required) required.add(name);
  }
  return { properties, required };
}

function collectRequestFields(
  schema: Record<string, unknown>,
  prefix: string,
  ancestorsRequired: boolean
): LoopRequestField[] {
  const { properties, required } = objectShape(schema);
  if (Object.keys(properties).length === 0) return [];
  const fields: LoopRequestField[] = [];
  for (const [name, raw] of Object.entries(properties)) {
    const property = asRecord(raw) ?? {};
    const path = prefix === "" ? name : `${prefix}.${name}`;
    const fieldRequired = ancestorsRequired && required.has(name);
    const nestedShape = objectShape(property);
    if (Object.keys(nestedShape.properties).length > 0 && schemaContainsEntityField(property)) {
      fields.push(...collectRequestFields(property, path, fieldRequired));
      continue;
    }
    fields.push({
      name: path,
      required: fieldRequired,
      description: typeof property.description === "string" ? property.description : "",
      control: fieldControl(property),
    });
  }
  return fields;
}

export function isLoopRequestFieldSchema(schema: unknown): boolean {
  return loopRequestFields(schema).length > 0;
}

/** Human label for a schema field: "migration_url" / "dryRun" → "Migration url" / "Dry run". */
export function loopRequestFieldLabel(field: Pick<LoopRequestField, "name">): string {
  const leaf = field.name.split(".").at(-1) ?? field.name;
  const words = leaf
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/[_-]+/g, " ")
    .trim();
  if (words === "") return field.name;
  return words.charAt(0).toUpperCase() + words.slice(1).toLowerCase();
}

function parseFieldValue(
  field: LoopRequestField,
  raw: string,
  locale = getLocale()
): { value?: unknown; error?: string } {
  const label = loopRequestFieldLabel(field);
  const trimmed = raw.trim();
  if (trimmed === "") {
    return field.required ? { error: m.loops_label_is_required({ label }, { locale }) } : {};
  }
  switch (field.control.kind) {
    case "select": {
      const option = field.control.options.find(candidate => candidate.token === raw);
      return option
        ? { value: option.value }
        : { error: m.loops_label_must_be_an_offered_value({ label }, { locale }) };
    }
    case "boolean":
      if (trimmed === "true") return { value: true };
      if (trimmed === "false") return { value: false };
      return { error: m.loops_label_must_be_yes_or_no({ label }, { locale }) };
    case "number":
    case "integer": {
      const parsed = Number(trimmed);
      if (!Number.isFinite(parsed))
        return { error: m.loops_label_must_be_a_number({ label }, { locale }) };
      if (field.control.kind === "integer" && !Number.isInteger(parsed)) {
        return { error: m.loops_label_must_be_a_whole_number({ label }, { locale }) };
      }
      return { value: parsed };
    }
    case "text":
    case "entity":
      return { value: trimmed };
    case "entity-list": {
      try {
        const parsed: unknown = JSON.parse(trimmed);
        return Array.isArray(parsed) && parsed.every(value => typeof value === "string")
          ? { value: parsed }
          : { error: m.loops_label_must_contain_only_entity_ids({ label }, { locale }) };
      } catch {
        return { error: m.loops_label_must_contain_only_entity_ids({ label }, { locale }) };
      }
    }
    default:
      try {
        return { value: JSON.parse(trimmed) as unknown };
      } catch {
        return { error: m.loops_label_must_be_json({ label }, { locale }) };
      }
  }
}

export function checkLoopRequestFields(
  fields: readonly LoopRequestField[],
  values: Readonly<Record<string, string>>,
  locale = getLocale()
): LoopRequestPayloadCheck {
  const errors: Record<string, string> = {};
  const payload: Record<string, unknown> = {};
  for (const field of fields) {
    const { value, error } = parseFieldValue(field, values[field.name] ?? "", locale);
    if (error) {
      errors[field.name] = error;
      continue;
    }
    if (value !== undefined) setPathValue(payload, field.name, value);
  }
  const ok = Object.keys(errors).length === 0;
  return ok ? { ok, errors, payload } : { ok, errors };
}

export function checkLoopRequestJson(
  text: string,
  schema: unknown,
  locale = getLocale()
): LoopRequestPayloadCheck {
  const trimmed = text.trim();
  if (trimmed === "") {
    const required = stringList(asRecord(schema)?.required);
    if (required.length === 0) return { ok: true, errors: {}, payload: {} };
    return {
      ok: false,
      errors: Object.fromEntries(
        required.map(key => [key, m.loops_key_is_required({ key }, { locale })])
      ),
    };
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return { ok: false, errors: { payload: m.loops_payload_must_be_json({}, { locale }) } };
  }
  const record = asRecord(schema);
  if (record?.type === "object" && asRecord(parsed) === null) {
    return { ok: false, errors: { payload: m.loops_payload_must_be_an_object({}, { locale }) } };
  }
  const missing = stringList(record?.required).filter(key => {
    const value = asRecord(parsed);
    return value !== null && !Object.hasOwn(value, key);
  });
  if (missing.length > 0) {
    return {
      ok: false,
      errors: Object.fromEntries(
        missing.map(key => [key, m.loops_key_is_required({ key }, { locale })])
      ),
    };
  }
  return { ok: true, errors: {}, payload: asRecord(parsed) ?? { value: parsed } };
}

export function loopRequestFieldSeed(
  fields: readonly LoopRequestField[],
  source: unknown
): Record<string, string> {
  const record = asRecord(source) ?? {};
  const seed: Record<string, string> = {};
  for (const field of fields) {
    const value = pathValue(record, field.name);
    if (value === undefined) {
      seed[field.name] = "";
      continue;
    }
    if (field.control.kind === "select") {
      seed[field.name] =
        field.control.options.find(option => jsonValueEqual(option.value, value))?.token ?? "";
      continue;
    }
    seed[field.name] = typeof value === "string" ? value : (JSON.stringify(value) ?? "");
  }
  return seed;
}

function pathValue(record: Record<string, unknown>, path: string): unknown {
  let current: unknown = record;
  for (const part of path.split(".")) {
    const object = asRecord(current);
    if (!object || !Object.hasOwn(object, part)) return undefined;
    current = object[part];
  }
  return current;
}

function setPathValue(record: Record<string, unknown>, path: string, value: unknown): void {
  const parts = path.split(".");
  let current = record;
  for (let index = 0; index < parts.length - 1; index += 1) {
    const part = parts[index];
    const existing = asRecord(current[part]);
    if (existing) {
      current = existing;
      continue;
    }
    const child: Record<string, unknown> = {};
    current[part] = child;
    current = child;
  }
  current[parts[parts.length - 1]] = value;
}

export function loopRequestFieldKind(field: LoopRequestField): string {
  if (field.control.kind === "text") return "string";
  if (field.control.kind === "select") return "enum";
  if (field.control.kind === "entity") return field.control.entityKind;
  if (field.control.kind === "entity-list") return `${field.control.entityKind}[]`;
  return field.control.kind;
}

function jsonValueEqual(left: unknown, right: unknown): boolean {
  if (Object.is(left, right)) return true;
  if (Array.isArray(left) && Array.isArray(right)) {
    return (
      left.length === right.length &&
      left.every((value, index) => jsonValueEqual(value, right[index]))
    );
  }
  const leftRecord = asRecord(left);
  const rightRecord = asRecord(right);
  if (!leftRecord || !rightRecord) return false;
  const leftKeys = Object.keys(leftRecord);
  const rightKeys = Object.keys(rightRecord);
  return (
    leftKeys.length === rightKeys.length &&
    leftKeys.every(
      key => Object.hasOwn(rightRecord, key) && jsonValueEqual(leftRecord[key], rightRecord[key])
    )
  );
}
