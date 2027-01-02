import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { SettingsAlwaysOnSection, SettingsUpdateAlwaysOnRequest } from "../types";
import { parsePositiveDurationMilliseconds } from "./terminal-settings-duration";

export type AlwaysOnPanel = "inspection" | "notifications" | "agents";
export type AlwaysOnConfig = SettingsAlwaysOnSection["config"];
/** The largest team that the daemon accepts for one agent. */
export const MAX_TEAM_MEMBERS = 16;
const MIB = 1024 * 1024;

interface DraftRow {
  id: string;
  value: string;
  initialValue?: string;
}

export interface AlwaysOnDraft {
  patterns: DraftRow[];
  delays: DraftRow[];
  phoneNotices: boolean;
  quiet: string;
  usd: string;
  tokens: string;
  expiry: string;
  delivery: boolean;
  suggestions: boolean;
  tidy: boolean;
  swarm: boolean;
  members: string;
  notices: string;
  moveSize?: string;
  moveTimeout?: string;
}

// Quote one argument at a time. An argument with whitespace must survive a round trip.
export function formatArgument(value: string) {
  return /[\s"\\]/.test(value) ? JSON.stringify(value) : value;
}

// Equal values can occur more than once. Keep their identities while the user edits the draft.
function initialRows(values: string[]): DraftRow[] {
  const counts = new Map<string, number>();
  return values.map(value => {
    const ordinal = counts.get(value) ?? 0;
    counts.set(value, ordinal + 1);
    return { id: ordinal + ":" + value, value, initialValue: value };
  });
}

export function draftValues(draft: AlwaysOnDraft | null) {
  if (!draft) return null;
  const { patterns, delays, ...fields } = draft;
  return {
    ...fields,
    patterns: patterns.map(row => row.value),
    delays: delays.map(row => row.value),
  };
}

export function alwaysOnDraft(c: AlwaysOnConfig, locale: Locale): AlwaysOnDraft {
  return {
    patterns: initialRows(c.inspection.map(p => p.argv.map(formatArgument).join(" "))),
    delays: initialRows(c.reminder_delays),
    phoneNotices: c.notices,
    quiet: c.quiet_hours,
    usd: String(c.monthly_usd_limit).replace(".", locale === "pt-BR" ? "," : "."),
    tokens: String(c.monthly_token_limit),
    expiry: c.hold_timeout,
    delivery: c.delivery_check,
    suggestions: c.routine_suggestions,
    tidy: c.memory_tidy,
    swarm: c.swarm_enabled,
    members: String(c.swarm_max_live_members),
    notices: String(c.notices_per_day),
    moveSize:
      c.move_max_payload_bytes == null
        ? undefined
        : String(c.move_max_payload_bytes / MIB).replace(".", locale === "pt-BR" ? "," : "."),
    moveTimeout: c.move_phase_timeout,
  };
}

function patternArgv(pattern: string): string[] | undefined {
  const argv: string[] = [];
  const input = pattern.trim();
  let offset = 0;
  for (const match of input.matchAll(/("(?:[^"\\]|\\.)*"|[^\s"\\]+)(?:[ \t]+|$)/gy)) {
    const token = match[1];
    let arg = token;
    if (token.startsWith('"')) {
      try {
        arg = JSON.parse(token);
      } catch {
        return undefined;
      }
    }
    if (
      !arg.trim() ||
      arg.includes("\0") ||
      /[\r\n]/.test(arg) ||
      (arg !== "*" && arg.includes("*"))
    )
      return undefined;
    argv.push(arg);
    offset += match[0].length;
  }
  if (offset !== input.length || !argv.length || /[*/\\ \t]/.test(argv[0])) return undefined;
  return argv;
}

function validQuietHours(value: string) {
  if (!value) return true;
  return (
    /^(?:[01]\d|2[0-3]):[0-5]\d-(?:[01]\d|2[0-3]):[0-5]\d$/.test(value) &&
    value.slice(0, 5) !== value.slice(6)
  );
}

function moveLimits(draft: AlwaysOnDraft, locale: Locale, errors: Record<string, string>) {
  const limits: SettingsUpdateAlwaysOnRequest["config"] = {};
  if (draft.moveSize !== undefined) {
    const size = Number(draft.moveSize.replace(",", ".")) * MIB;
    const decimal = locale === "pt-BR" ? /^\d+(,\d+)?$/ : /^\d+(\.\d+)?$/;
    if (
      !decimal.test(draft.moveSize) ||
      !Number.isSafeInteger(size) ||
      size < MIB ||
      size > 256 * MIB
    )
      errors.moveSize = m.settings_forms_ao_move_size_error({}, { locale });
    else limits.move_max_payload_bytes = size;
  }
  if (draft.moveTimeout !== undefined) {
    const ms = parsePositiveDurationMilliseconds(draft.moveTimeout);
    if (!ms || ms < 60_000 || ms > 15 * 60_000)
      errors.moveTimeout = m.settings_forms_ao_move_timeout_error({}, { locale });
    else limits.move_phase_timeout = draft.moveTimeout;
  }
  return limits;
}

export function alwaysOnPatch(panel: AlwaysOnPanel, draft: AlwaysOnDraft, locale: Locale) {
  const errors: Record<string, string> = {};
  const config: SettingsUpdateAlwaysOnRequest["config"] = {};
  if (panel === "inspection") {
    config.inspection = draft.patterns.map((pattern, index) => {
      const argv = patternArgv(pattern.value);
      if (!argv) errors[`pattern-${index}`] = m.settings_forms_ao_pattern_error({}, { locale });
      return { argv: argv ?? [] };
    });
  } else if (panel === "notifications") {
    let previous = 0;
    for (const [i, raw] of draft.delays.entries()) {
      const ms = parsePositiveDurationMilliseconds(raw.value);
      if (!ms || !Number.isFinite(ms) || ms <= previous)
        errors[`delay-${i}`] = m.settings_forms_ao_delay_error({}, { locale });
      previous = ms ?? 0;
    }
    if (!validQuietHours(draft.quiet))
      errors.quiet = m.settings_forms_ao_quiet_error({}, { locale });
    config.reminder_delays = draft.delays.map(row => row.value);
    config.quiet_hours = draft.quiet;
    config.notices = draft.phoneNotices;
  } else {
    const decimal = locale === "pt-BR" ? /^\d+(,\d+)?$/ : /^\d+(\.\d+)?$/;
    const tokens = Number(draft.tokens),
      usd = Number(draft.usd.replace(",", ".")),
      members = Number(draft.members);
    if (!/^\d+$/.test(draft.tokens) || !Number.isSafeInteger(tokens))
      errors.tokens = m.settings_forms_ao_tokens_error({}, { locale });
    if (!decimal.test(draft.usd) || !Number.isFinite(usd))
      errors.usd = m.settings_forms_ao_usd_error({}, { locale });
    const ms = parsePositiveDurationMilliseconds(draft.expiry);
    if (!ms || !Number.isFinite(ms) || ms < 1)
      errors.expiry = m.settings_forms_ao_expiry_error({}, { locale });
    if (!/^\d+$/.test(draft.members) || members < 1 || members > MAX_TEAM_MEMBERS)
      errors.members = m.settings_forms_ao_members_error({ max: MAX_TEAM_MEMBERS }, { locale });
    const notices = Number(draft.notices);
    if (!/^\d+$/.test(draft.notices) || notices > 50)
      errors.notices = m.settings_forms_ao_notices_error({}, { locale });
    config.notices_per_day = notices;
    config.monthly_token_limit = tokens;
    config.monthly_usd_limit = usd;
    config.hold_timeout = draft.expiry;
    config.delivery_check = draft.delivery;
    config.routine_suggestions = draft.suggestions;
    config.memory_tidy = draft.tidy;
    Object.assign(config, moveLimits(draft, locale, errors));
    config.swarm_enabled = draft.swarm;
    config.swarm_max_live_members = members;
  }
  return { errors, config };
}
