import type { PillTone } from "@compozy/ui";

import type { AutomationJob } from "../types";

export interface JobReadStatusBadge {
  label: string;
  tone: PillTone;
}

const READ_STATUS_META: Record<string, JobReadStatusBadge> = {
  ok: { label: "Verified clean", tone: "success" },
  briefing: { label: "Briefing sent", tone: "info" },
  incomplete_read: { label: "Incomplete read", tone: "warning" },
  failed: { label: "Tool error", tone: "destructive" },
  skipped: { label: "Skipped", tone: "neutral" },
};

/** Maps a job's durable `last_read_status` onto a user-facing pill label and tone. */
export function automationReadStatusBadge(
  status: AutomationJob["last_read_status"] | string | null | undefined
): JobReadStatusBadge | null {
  const code = typeof status === "string" ? status : status?.read_status;
  if (!code) return null;
  return READ_STATUS_META[code] ?? null;
}
