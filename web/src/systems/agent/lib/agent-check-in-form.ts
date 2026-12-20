import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import type { AgentHeartbeatPayload } from "../types";
import { serializeAgentHeartbeatSource } from "./agent-authored-file-source";
import { formatClock } from "./agent-check-in-preview";
import {
  EMPTY_AUTHORITY,
  composeCheckInAuthority,
  countAuthorityChanges,
  readCheckInAuthority,
  type CheckInAuthorityForm,
} from "./agent-check-in-authority";
import { readCheckInSources, type CheckInSource } from "./agent-check-in-sources";
import {
  markdownBlock,
  parseFrontmatter,
  splitFrontmatter,
  type FileBlock,
  type FrontmatterMap,
  type FrontmatterValue,
} from "./agent-frontmatter";

export const HOW_OFTEN = [
  { label: () => "5 min", minutes: 5 },
  { label: () => "15 min", minutes: 15 },
  { label: () => "30 min", minutes: 30 },
  {
    label: (locale: Locale) => m.agent_editors_1_hr({}, { locale }),
    minutes: 60,
  },
  {
    label: (locale: Locale) => m.agent_editors_2_hr({}, { locale }),
    minutes: 120,
  },
  {
    label: (locale: Locale) => m.agent_editors_4_hr({}, { locale }),
    minutes: 240,
  },
] as const;

export const LOOK_AT_IDS = [
  "session_health",
  "sessions_idle",
  "automations_failed",
  "monitors_fired",
  "work_log",
] as const;

export const LUNCH: readonly [number, number] = [12, 13];
const ALL_DAY: readonly [number, number] = [0, 24];
const DEFAULT_STOP = 2;

/** HEARTBEAT.md as the Heartbeat page shows it, with what the page must carry through a save. */
export interface CheckInSettings {
  activeDays?: readonly CheckInWeekday[];
  stop: number;
  hours: readonly [number, number];
  lunch: boolean;
  looksAt: readonly string[];
  /** `context.sources` in file order, each entry as written, `with` values included. */
  sources: readonly CheckInSource[];
  also: string;
  timezone: string;
  /** What check-ins may change and the declared actions; caps ride along unedited. */
  authority: CheckInAuthorityForm;
  kept: {
    version: number;
    enabled: boolean;
    summary?: string;
    /** The file's own spelling, reused until the slider moves off `stop`. */
    interval: { text: string | null; stop: number };
    /** The file lists `include`; otherwise every built-in stays implicit until one turns off. */
    listsIncludes: boolean;
    dayTimezone?: string;
    activeWindowDays?: CheckInWeekday[];
    quietWindowDays?: CheckInWeekday[];
  };
}

export interface CheckInDefaults {
  /** The stop that matches `agents.heartbeat.default_interval`. */
  defaultStop: number;
  timezone: string;
}

export function localTimezone() {
  return Intl.DateTimeFormat().resolvedOptions().timeZone;
}

/** No file means the daemon's own timer policy: all day, every built-in. */
export function blankCheckIns({ defaultStop, timezone }: CheckInDefaults): CheckInSettings {
  return {
    stop: defaultStop,
    activeDays: CHECK_IN_WEEKDAYS,
    hours: ALL_DAY,
    lunch: false,
    looksAt: LOOK_AT_IDS,
    sources: [],
    also: "",
    timezone,
    authority: EMPTY_AUTHORITY,
    kept: {
      version: 1,
      enabled: true,
      interval: { text: null, stop: -1 },
      listsIncludes: false,
    },
  };
}

/** A Go duration like `30m` or `1h30m`, in minutes; `null` when it isn't one. */
export function durationMinutes(text: string | null | undefined) {
  const match = text?.trim().match(/^(?:(\d+)h)?(?:(\d+)m)?(?:0s)?$/);
  if (!match || (match[1] === undefined && match[2] === undefined)) return null;
  return Number(match[1] ?? 0) * 60 + Number(match[2] ?? 0);
}

/** The first stop the config lets the slider reach; an unknown limit starts at the first stop. */
export function floorStop(minInterval: string | null | undefined) {
  const minutes = durationMinutes(minInterval);
  if (minutes === null) return 0;
  const index = HOW_OFTEN.findIndex(stop => stop.minutes >= minutes);
  return index < 0 ? HOW_OFTEN.length - 1 : index;
}

function stopOf(minutes: number | null) {
  return HOW_OFTEN.findIndex(stop => stop.minutes === minutes);
}

function halfHour(text: FrontmatterValue | undefined) {
  if (typeof text !== "string") return null;
  const match = /^(\d{2}):(00|30)$/.exec(text.trim());
  if (!match) return null;
  const hour = Number(match[1]) + (match[2] === "30" ? 0.5 : 0);
  return hour < 24 ? hour : null;
}

export const CHECK_IN_WEEKDAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const;
export type CheckInWeekday = (typeof CHECK_IN_WEEKDAYS)[number];

function readDays(value: FrontmatterValue | undefined) {
  if (value === undefined) return undefined;
  if (!Array.isArray(value) || value.length === 0) return null;
  const days = new Set(
    (value as unknown[]).map(day => (typeof day === "string" ? day.trim().toLowerCase() : ""))
  );
  const normalized = CHECK_IN_WEEKDAYS.filter(day => days.has(day));
  return normalized.length === days.size ? normalized : null;
}

interface Window {
  days?: CheckInWeekday[];
  timezone: string;
  range: readonly [number, number];
}

function readWindow(value: FrontmatterValue): Window | null {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return null;
  const window = value as FrontmatterMap;
  if (!hasOnlyKeys(window, ["days", "start", "end", "timezone"])) return null;
  const days = readDays(window.days);
  if (days === null) return null;
  const start = halfHour(window.start);
  const end = halfHour(window.end);
  if (start === null || end === null || typeof window.timezone !== "string") return null;
  // Keep the authored start day for a shift that crosses midnight.
  const close = end === 0 && start > 0 ? 24 : end;
  return close > start || days ? { timezone: window.timezone, days, range: [start, close] } : null;
}

/** One window at most, or `undefined` when the form can't draw what's there. */
function readWindows(value: FrontmatterValue | undefined) {
  if (value === undefined || value === null) return null;
  if (!Array.isArray(value)) return undefined;
  const items = value as readonly FrontmatterValue[];
  if (items.length === 0) return null;
  if (items.length > 1) return undefined;
  return readWindow(items[0]!) ?? undefined;
}

function hasOnlyKeys(map: FrontmatterMap, keys: readonly string[]) {
  const allowed = new Set(keys);
  return Object.keys(map).every(key => allowed.has(key));
}

function asMap(value: FrontmatterValue | undefined): FrontmatterMap | null {
  if (value === undefined || value === null) return {};
  if (typeof value !== "object" || Array.isArray(value)) return null;
  return value as FrontmatterMap;
}

export interface ParsedCheckIns {
  settings: CheckInSettings;
  block: FileBlock | null;
}

/** No `include` means every built-in; an explicit empty list means none. */
function readInclude(context: FrontmatterMap) {
  const include = context.include ?? LOOK_AT_IDS;
  if (!Array.isArray(include)) return null;
  const items = include as readonly FrontmatterValue[];
  const known: readonly string[] = LOOK_AT_IDS;
  return items.every(item => typeof item === "string" && known.includes(item))
    ? (items as readonly string[])
    : null;
}

function readSettings(
  data: FrontmatterMap,
  body: string,
  defaults: CheckInDefaults
): CheckInSettings | null {
  const preferences = asMap(data.preferences);
  const context = asMap(data.context);
  if (!preferences || !context) return null;
  const keys = ["version", "enabled", "summary", "preferences", "context", "check_ins", "actions"];
  if (!hasOnlyKeys(data, keys)) return null;
  const authority = readCheckInAuthority(data);
  if (
    !hasOnlyKeys(preferences, [
      "min_interval",
      "active_hours",
      "quiet_windows",
      "active_days",
      "timezone",
    ])
  )
    return null;
  if (!hasOnlyKeys(context, ["include", "sources"])) return null;
  const activeDays = readDays(preferences.active_days);
  const dayTimezone = preferences.timezone;
  if (
    activeDays === null ||
    (dayTimezone !== undefined && (typeof dayTimezone !== "string" || !dayTimezone.trim()))
  )
    return null;
  const looksAt = readInclude(context);
  const sources = readCheckInSources(context.sources);
  const active = readWindows(preferences.active_hours);
  const quiet = readWindows(preferences.quiet_windows);
  if (!looksAt || !sources || !authority || active === undefined || quiet === undefined) {
    return null;
  }
  if (quiet && (quiet.range[0] !== LUNCH[0] || quiet.range[1] !== LUNCH[1])) return null;
  if (active && quiet && active.timezone !== quiet.timezone) return null;
  const text = typeof preferences.min_interval === "string" ? preferences.min_interval : null;
  const stop = text === null ? defaults.defaultStop : stopOf(durationMinutes(text));
  if (stop < 0) return null;
  return {
    stop,
    activeDays: activeDays ?? CHECK_IN_WEEKDAYS,
    hours: active?.range ?? ALL_DAY,
    lunch: quiet !== null,
    looksAt,
    sources,
    also: body,
    timezone: active?.timezone ?? quiet?.timezone ?? dayTimezone ?? defaults.timezone,
    authority,
    kept: {
      dayTimezone,
      activeWindowDays: active?.days,
      quietWindowDays: quiet?.days,
      version: typeof data.version === "number" ? data.version : 1,
      enabled: data.enabled !== false,
      ...(typeof data.summary === "string" ? { summary: data.summary } : {}),
      interval: { text, stop },
      listsIncludes: context.include !== undefined && context.include !== null,
    },
  };
}

export function parseCheckInsFile(source: string, defaults: CheckInDefaults): ParsedCheckIns {
  const blank = blankCheckIns(defaults);
  const file = splitFrontmatter(source);
  if (!file) return { settings: blank, block: "mistake" };
  const data = file.metadata === null ? {} : parseFrontmatter(file.metadata);
  if (!data) return { settings: blank, block: "settings" };
  const body = file.body.trimEnd();
  const block = markdownBlock(body);
  if (block) return { settings: blank, block };
  const settings = readSettings(data, body, defaults);
  return settings ? { settings, block: null } : { settings: blank, block: "settings" };
}

function clock(hour: number) {
  return hour === 24 ? "00:00" : formatClock(hour);
}

export function composeCheckInsFile(settings: CheckInSettings) {
  const { kept, hours, timezone } = settings;
  const allDay = hours[0] === ALL_DAY[0] && hours[1] === ALL_DAY[1];
  const days = settings.activeDays?.length === 7 ? undefined : settings.activeDays;
  const window = (range: readonly [number, number], windowDays?: CheckInWeekday[]) => ({
    days: windowDays,
    timezone,
    start: clock(range[0]),
    end: clock(range[1]),
  });
  return serializeAgentHeartbeatSource({
    guidance_markdown: settings.also,
    frontmatter: {
      version: kept.version,
      enabled: kept.enabled,
      summary: kept.summary,
      preferences: {
        min_interval:
          settings.stop === kept.interval.stop
            ? (kept.interval.text ?? undefined)
            : `${HOW_OFTEN[settings.stop]!.minutes}m`,
        active_days: days ? [...days] : undefined,
        timezone: kept.dayTimezone ?? (days && allDay ? timezone : undefined),
        active_hours: allDay ? [] : [window(hours, kept.activeWindowDays)],
        quiet_windows: settings.lunch ? [window(LUNCH, kept.quietWindowDays)] : [],
      },
      context: {
        include:
          !kept.listsIncludes && settings.looksAt.length === LOOK_AT_IDS.length
            ? undefined
            : [...settings.looksAt],
        sources: settings.sources.length > 0 ? [...settings.sources] : undefined,
      },
      ...composeCheckInAuthority(settings.authority),
    },
  });
}

export function checkInsFromPayload(payload: AgentHeartbeatPayload, timezone = localTimezone()) {
  const digest = payload.digest ?? "";
  const subset = payload.config_provenance?.subset;
  const stop = stopOf(durationMinutes(subset?.default_interval));
  const defaults = { defaultStop: stop < 0 ? DEFAULT_STOP : stop, timezone };
  if (!payload.present) {
    return { digest, source: "", form: blankCheckIns(defaults), block: null, missing: true };
  }
  const source = serializeAgentHeartbeatSource(payload);
  if (!payload.valid) {
    const form = blankCheckIns(defaults);
    return { digest, source, form, block: "mistake" as const, missing: false };
  }
  const { settings, block } = parseCheckInsFile(source, defaults);
  return { digest, source, form: settings, block, missing: false };
}

export function countCheckInChanges(a: CheckInSettings, b: CheckInSettings) {
  return (
    [
      a.stop !== b.stop,
      (a.activeDays ?? CHECK_IN_WEEKDAYS).join() !== (b.activeDays ?? CHECK_IN_WEEKDAYS).join(),
      a.hours.join() !== b.hours.join(),
      a.lunch !== b.lunch,
      a.looksAt.join() !== b.looksAt.join(),
      JSON.stringify(a.sources) !== JSON.stringify(b.sources),
      a.also !== b.also,
    ].filter(Boolean).length + countAuthorityChanges(a.authority, b.authority)
  );
}

export {
  dayCells,
  everyLabel,
  formatClock,
  hourInZone,
  previewNextCheckIn,
  scheduleSummary,
  scheduledNextCheckIn,
  weekdayInZone,
  type NextCheckIn,
} from "./agent-check-in-preview";
