import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { Platform } from "react-native";

import type { RequestSubject, SubjectField } from "@/data/credential-subject";
import type { CredentialRequest } from "@/data/credentials";
import { numberFormat } from "@/lib/number-format";
import { pluralForm } from "@/lib/plural";

import type { ApprovalProblem } from "./approval-outcome";
import type { ApprovalScope } from "./credential-store";
import { visibleText } from "./visible-text";

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
const HOUR_SECONDS = 3_600;
const CODE_GROUP = /.{4}(?=.)/g;

interface SensorWords {
  about: Message;
  locked: Message;
  missing: Message;
  changed: Message;
}

const IOS: SensorWords = {
  about: m.mobile_credentials_about_ios,
  locked: m.mobile_credentials_locked_ios,
  missing: m.mobile_credentials_missing_ios,
  changed: m.mobile_credentials_changed_ios,
};
const ANDROID: SensorWords = {
  about: m.mobile_credentials_about_android,
  locked: m.mobile_credentials_locked_android,
  missing: m.mobile_credentials_missing_android,
  changed: m.mobile_credentials_changed_android,
};
/** One text covers every phone of a platform, as on the lock screen. */
export const SENSOR = Platform.select({ ios: IOS, default: ANDROID });

export interface ItemFields {
  key: string;
  vault: string;
  item: string;
  fields: SubjectField[];
}

/** Two items can have the same name and the same field label, so the IDs make the groups. */
export function fieldsByItem({ fields }: Pick<RequestSubject, "fields">): ItemFields[] {
  const groups = new Map<string, ItemFields>();
  for (const field of fields) {
    const key = `${field.vaultId}/${field.itemId}`;
    const group = groups.get(key);
    if (group) group.fields.push(field);
    else groups.set(key, { key, vault: field.vault, item: field.item, fields: [field] });
  }
  return [...groups.values()];
}

/** The name of the item, or null when the request needs more than one. */
export function onlyItem(subject: RequestSubject): string | null {
  const [first, ...others] = fieldsByItem(subject);
  return first && others.length === 0 ? visibleText(first.item) : null;
}

/** The title of a request. `mark` can set off the item name from the rest of the text. */
export function requestTitle(
  subject: RequestSubject,
  locale: Locale,
  mark: (name: string) => string = name => name
): string {
  const item = onlyItem(subject);
  if (item !== null) return m.mobile_credentials_use_item({ item: mark(item) }, { locale });
  return m.mobile_credentials_use_items({ count: fieldsByItem(subject).length }, { locale });
}

export function approveReason(subject: RequestSubject, computer: string, locale: Locale): string {
  const item = onlyItem(subject);
  if (item !== null) {
    return m.mobile_credentials_approve_reason({ item, computer }, { locale });
  }
  const count = fieldsByItem(subject).length;
  return m.mobile_credentials_approve_reason_items({ count, computer }, { locale });
}

export function targetText({ target }: SubjectField, locale: Locale): string {
  switch (target.kind) {
    case "env":
      return m.mobile_credentials_to_variable({ name: visibleText(target.name) }, { locale });
    case "stdin":
      return m.mobile_credentials_to_input({}, { locale });
    case "prompt":
      return m.mobile_credentials_to_prompt({}, { locale });
  }
}

export function fieldText({ label, kind }: SubjectField, locale: Locale): string {
  const name = visibleText(label);
  if (kind !== "one_time_code") return name;
  return `${name} · ${m.mobile_credentials_one_time_code({}, { locale })}`;
}

export function durationText(seconds: number, locale: Locale): string {
  const inHours = seconds % HOUR_SECONDS === 0;
  const count = inHours ? seconds / HOUR_SECONDS : Math.round(seconds / 60);
  const one = pluralForm(count, locale) === "one";
  if (inHours) {
    return one
      ? m.mobile_credentials_hours_one({ count }, { locale })
      : m.mobile_credentials_hours_other({ count }, { locale });
  }
  return one
    ? m.mobile_credentials_minutes_one({ count }, { locale })
    : m.mobile_credentials_minutes_other({ count }, { locale });
}

export function clockTime(date: Date, locale: Locale): string {
  return date.toLocaleTimeString(locale, { hour: "numeric", minute: "2-digit" });
}

export function scopeText(scope: ApprovalScope, locale: Locale): string {
  return scope.kind === "once"
    ? m.mobile_credentials_scope_once({}, { locale })
    : durationText(scope.seconds, locale);
}

/** What a time choice allows, with its end. Null for one use. */
export function scopeNote(scope: ApprovalScope, now: Date, locale: Locale): string | null {
  if (scope.kind === "once") return null;
  const time = clockTime(new Date(now.getTime() + scope.seconds * 1000), locale);
  return m.mobile_credentials_scope_note({ time }, { locale });
}

/** The time that is left, such as "23 h". It never says zero while the time runs. */
export function timeLeft(until: Date, now: Date, locale: Locale): string {
  const left = until.getTime() - now.getTime();
  if (left >= HOUR_MS) {
    const count = Math.floor(left / HOUR_MS);
    return m.mobile_credentials_left_hours({ count }, { locale });
  }
  const count = Math.max(1, Math.ceil(left / MINUTE_MS));
  return m.mobile_credentials_left_minutes({ count }, { locale });
}

export function usesText(uses: number, locale: Locale): string {
  const count = numberFormat(locale).format(uses);
  return pluralForm(uses, locale) === "one"
    ? m.mobile_credentials_uses_one({ count }, { locale })
    : m.mobile_credentials_uses_other({ count }, { locale });
}

/** Three groups of four, so two people can compare the code aloud. */
export function groupedCode(code: string): string {
  return code.replace(CODE_GROUP, "$& ");
}

export function problemText(problem: ApprovalProblem, computer: string, locale: Locale): string {
  switch (problem) {
    case "offline":
      return m.mobile_credentials_offline({ computer }, { locale });
    case "biometrics_locked":
      return SENSOR.locked({}, { locale });
    case "biometrics_missing":
      return SENSOR.missing({}, { locale });
    case "biometrics_changed":
      return SENSOR.changed({}, { locale });
    case "not_set_up":
      return m.mobile_credentials_not_set_up({}, { locale });
    case "clock":
      return m.mobile_credentials_clock({}, { locale });
    case "mismatch":
      return m.mobile_credentials_mismatch({}, { locale });
    case "failed":
      return m.mobile_credentials_failed({ computer }, { locale });
  }
}

/** The words of a setup or of a confirmation, where no request waits. */
export function setupProblemText(
  problem: ApprovalProblem,
  computer: string,
  locale: Locale
): string {
  if (problem === "offline") return m.mobile_credentials_set_up_offline({ computer }, { locale });
  if (problem === "failed") return m.mobile_credentials_set_up_failed({ computer }, { locale });
  return problemText(problem, computer, locale);
}

const CANCELED: Record<string, Message | undefined> = {
  prompt_closed: m.mobile_credentials_canceled_prompt,
  source_disconnected: m.mobile_credentials_canceled_source,
  source_reset: m.mobile_credentials_canceled_source,
  source_changed: m.mobile_credentials_canceled_source,
  session_ended: m.mobile_credentials_canceled_session,
};

/** How long an approval lasts, or that its access ended before. */
function accessText({ grant }: CredentialRequest, locale: Locale): string {
  if (grant?.state === "revoked") return m.mobile_credentials_revoked({}, { locale });
  if (grant?.scope !== "session") return m.mobile_credentials_approved_once({}, { locale });
  const time = clockTime(new Date(grant.expires_at), locale);
  return m.mobile_credentials_approved_until({ time }, { locale });
}

function deniedText({ decided_by }: CredentialRequest, here: boolean, locale: Locale): string {
  if (here) return m.mobile_credentials_denied({}, { locale });
  if (decided_by?.name) {
    return m.mobile_credentials_denied_on({ device: decided_by.name }, { locale });
  }
  return decided_by && decided_by.device_id !== "local"
    ? m.mobile_credentials_denied_other({}, { locale })
    : m.mobile_credentials_denied_computer({}, { locale });
}

export interface RequestResult {
  approved: boolean;
  title: string;
  detail: string | null;
}

/** How a request ended and who decided. `here`: this phone sent the decision. */
export function resultText(
  request: CredentialRequest,
  here: boolean,
  locale: Locale
): RequestResult {
  const decider = request.decided_by;
  const device = decider && !here ? decider.name : "";
  switch (request.status) {
    case "approved": {
      const access = accessText(request, locale);
      if (!device) return { approved: true, title: access, detail: null };
      const title = m.mobile_credentials_approved_on({ device }, { locale });
      return { approved: true, title, detail: access };
    }
    case "denied": {
      return { approved: false, title: deniedText(request, here, locale), detail: null };
    }
    case "canceled": {
      const reason = CANCELED[request.reason] ?? m.mobile_credentials_canceled_agent;
      return { approved: false, title: reason({}, { locale }), detail: null };
    }
    default:
      return {
        approved: false,
        title: m.mobile_credentials_expired({}, { locale }),
        detail: null,
      };
  }
}
