import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import type { PillTone } from "@compozy/ui";

import type { AutomationJob } from "../types";

export interface JobReadStatusBadge {
  label: string;
  tone: PillTone;
}

const readStatusMetaForLocale = (locale = getLocale()): Record<string, JobReadStatusBadge> => ({
  ok: { label: m.automation_verified_clean({}, { locale }), tone: "success" },
  briefing: { label: m.automation_briefing_sent({}, { locale }), tone: "info" },
  incomplete_read: { label: m.automation_incomplete_read({}, { locale }), tone: "warning" },
  failed: { label: m.automation_tool_error({}, { locale }), tone: "destructive" },
  skipped: { label: m.automation_skipped({}, { locale }), tone: "neutral" },
});

/** Maps a job's durable `last_read_status` onto a user-facing pill label and tone. */
export function automationReadStatusBadge(
  status: AutomationJob["last_read_status"] | string | null | undefined,
  locale = getLocale()
): JobReadStatusBadge | null {
  const code = typeof status === "string" ? status : status?.read_status;
  if (!code) return null;
  return readStatusMetaForLocale(locale)[code] ?? null;
}
