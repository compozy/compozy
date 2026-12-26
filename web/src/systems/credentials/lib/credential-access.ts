import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/credentials";
import type { PillTone } from "@compozy/ui";

import type { CredentialGrant } from "../types";
import { credentialFieldText } from "./credential-request-text";
import { listText, pluralOf } from "./locale-format";
import { commandLine, visibleText } from "./visible-text";

type AccessFields = CredentialGrant["fields"];

function fieldsByItem(fields: AccessFields, locale: Locale): [string, string][] {
  const items = new Map<string, string[]>();
  for (const field of fields) {
    const item = visibleText(field.item);
    const labels = items.get(item);
    const label = credentialFieldText(field, locale);
    if (labels) labels.push(label);
    else items.set(item, [label]);
  }
  return [...items].map(([item, labels]) => [item, listText(labels, locale)]);
}

/** The items of an access or a use. */
export function accessItemsText(fields: AccessFields, locale: Locale): string {
  return listText(
    fieldsByItem(fields, locale).map(([item]) => item),
    locale
  );
}

/** The fields. Each group has its item only when there is more than one. */
export function accessFieldsText(fields: AccessFields, locale: Locale): string {
  const groups = fieldsByItem(fields, locale);
  return groups
    .map(([item, labels]) => (groups.length === 1 ? labels : `${item}: ${labels}`))
    .join(" · ");
}

export function usesText(count: number, locale: Locale): string {
  const inputs = { count: count.toLocaleString(locale) };
  return pluralOf(count, locale) === "one"
    ? m.credentials_uses_one(inputs, { locale })
    : m.credentials_uses_other(inputs, { locale });
}

/** Where the fields of a use went. A command shows in the same form as in its request. */
export type UseDestination =
  | { kind: "command"; command: string }
  | { kind: "prompt"; program: string }
  /** A newer CompozyOS wrote it. */
  | { kind: "other"; text: string };

function property(value: object, key: string): unknown {
  return Reflect.get(value, key);
}

/** Reads the destination that the daemon recorded with the use. */
export function destinationOfUse(destination: string): UseDestination {
  const other: UseDestination = { kind: "other", text: visibleText(destination) };
  let value: unknown;
  try {
    value = JSON.parse(destination);
  } catch {
    return other;
  }
  if (typeof value !== "object" || value === null) return other;
  const kind = property(value, "kind");
  if (kind === "prompt") {
    const program = property(value, "program");
    return { kind, program: typeof program === "string" ? visibleText(program) : "" };
  }
  const command = property(value, "command");
  if (kind !== "command" || typeof command !== "string") return other;
  const args = property(value, "args");
  const words = Array.isArray(args) ? args.filter(arg => typeof arg === "string") : [];
  return { kind, command: commandLine(command, words) };
}

/** How a use ended. */
export function resultOfUse(result: string, locale: Locale): { text: string; tone: PillTone } {
  switch (result) {
    case "delivered":
      return { text: m.credentials_result_delivered({}, { locale }), tone: "success" };
    case "failed":
      return { text: m.credentials_result_failed({}, { locale }), tone: "destructive" };
    case "reading":
    case "starting":
      return { text: m.credentials_result_running({}, { locale }), tone: "neutral" };
    default:
      return { text: m.credentials_result_unknown({}, { locale }), tone: "warning" };
  }
}
