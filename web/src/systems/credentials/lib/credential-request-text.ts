import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/credentials";
import { formatDuration } from "@compozy/ui";

import type { CredentialRequest } from "../types";
import type { CredentialRequestSubject, CredentialSubjectField } from "./credential-subject";
import { visibleText } from "./visible-text";

/** The fields of one item. Two items can have a field with the same label. */
export interface CredentialItemGroup {
  key: string;
  vault: string;
  item: string;
  fields: CredentialSubjectField[];
}

export function credentialItemGroups(
  fields: readonly CredentialSubjectField[]
): CredentialItemGroup[] {
  const groups = new Map<string, CredentialItemGroup>();
  for (const field of fields) {
    const key = `${field.vault_id}/${field.item_id}`;
    const group = groups.get(key);
    if (group) group.fields.push(field);
    else
      groups.set(key, {
        key,
        vault: visibleText(field.vault),
        item: visibleText(field.item),
        fields: [field],
      });
  }
  return [...groups.values()];
}

/** The item, or how many items a request asks for. */
export function credentialItemsText(
  { fields }: Pick<CredentialRequestSubject, "fields">,
  locale: Locale
): string {
  const groups = credentialItemGroups(fields);
  return groups.length === 1
    ? groups[0]!.item
    : m.credentials_items_count({ count: groups.length.toLocaleString(locale) }, { locale });
}

const DEFAULT_CODE_LABEL = /^one-time (?:password|code)$/i;

export function credentialFieldText(
  field: { label: string; kind: string },
  locale: Locale
): string {
  const label = visibleText(field.label);
  if (field.kind !== "one_time_code") return label;
  const code = m.credentials_one_time_code({}, { locale });
  return label === "" || DEFAULT_CODE_LABEL.test(label) ? code : `${label} · ${code}`;
}

/** Hours alone above one hour, so the text stays correct between two readings of the clock. */
export function credentialExpiryText(expiresAt: string, now: number, locale: Locale): string {
  const left = Date.parse(expiresAt) - now;
  const unit = left >= 3_600_000 ? 3_600_000 : 60_000;
  const duration = formatDuration(Math.max(1, Math.floor(left / unit)) * unit, { locale });
  return m.credentials_expires_in({ duration }, { locale });
}

export function clockText(at: number | string, locale: Locale): string {
  return new Intl.DateTimeFormat(locale, { timeStyle: "short" }).format(new Date(at));
}

function approvedText({ decided_by, grant }: CredentialRequest, locale: Locale): string {
  const device = visibleText(decided_by?.name ?? "");
  const until = grant?.scope === "session" ? clockText(grant.expires_at, locale) : null;
  if (until && device) return m.credentials_approved_until_on({ until, device }, { locale });
  if (until) return m.credentials_approved_until({ until }, { locale });
  return device
    ? m.credentials_approved_once_on({ device }, { locale })
    : m.credentials_approved_once({}, { locale });
}

/** How a request ended and who decided it, in one line. */
export function credentialClosedText(request: CredentialRequest, locale: Locale): string {
  const { status, decided_by: by } = request;
  if (status === "approved") return approvedText(request, locale);
  if (status === "expired") return m.credentials_expired({}, { locale });
  if (status === "denied") {
    if (by?.name) return m.credentials_denied_on({ device: visibleText(by.name) }, { locale });
    return by && by.device_id !== "local"
      ? m.credentials_denied_on_other({}, { locale })
      : m.credentials_denied_on_computer({}, { locale });
  }
  return by?.kind === "session"
    ? m.credentials_canceled_by_agent({}, { locale })
    : m.credentials_canceled({}, { locale });
}

/** A time choice: once, or the hours that a session can use the fields. */
export function approvalTimeText(seconds: number, locale: Locale): string {
  if (seconds === 0) return m.credentials_once({}, { locale });
  if (seconds % 3600 !== 0) return formatDuration(seconds * 1000, { locale });
  const count = seconds / 3600;
  return new Intl.PluralRules(locale).select(count) === "one"
    ? m.credentials_hours_one({ count: count.toLocaleString(locale) }, { locale })
    : m.credentials_hours_other({ count: count.toLocaleString(locale) }, { locale });
}
