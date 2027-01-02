import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";

export type FollowUpItem = OperationResponse<
  "listAgentInstanceFollowUps",
  200
>["follow_ups"][number];
export type FollowUpAction =
  | { type: "toggle"; enabled: boolean }
  | { type: "add"; body: OperationRequestBody<"addAgentInstanceFollowUp"> }
  | { type: "update"; id: string; body: OperationRequestBody<"updateAgentInstanceFollowUp"> };

/**
 * Why the last save did not give what the person asked for. `unknown`: no answer came, so the item
 * can exist. `earlier_saved`: the Add before this one worked. `rule_ignored`: an older computer saved
 * the rest. `changed`: another window changed the same field first.
 */
export type FollowUpSaveFailure =
  | "failed"
  | "unknown"
  | "earlier_saved"
  | "rule_ignored"
  | "changed";

export interface CompanionFollowUps {
  scopeKey: string;
  items: readonly FollowUpItem[];
  due: readonly FollowUpItem[];
  pendingCount: number;
  enabled: boolean;
  readOnly: boolean;
  busy: boolean;
  loading: boolean;
  loadFailed: boolean;
  saveFailure: FollowUpSaveFailure | null;
  /**
   * The computer keeps what a wait expects, and it creates one item for a repeated Add. Undefined
   * while nothing proves it.
   */
  answerRules?: boolean;
  nextCheckAt?: string;
  remoteComputer?: string;
  onOpenMessage?: (id: string, search: { turn?: string; computer?: string }) => void;
  onAction: (action: FollowUpAction) => Promise<boolean>;
  onRetry: () => void;
}

export function partitionFollowUps(rows: readonly FollowUpItem[], instanceId: string, now: number) {
  const due: FollowUpItem[] = [];
  const items: FollowUpItem[] = [];
  const seen = new Set<string>();
  for (const item of rows) {
    if (
      item.instance_id !== instanceId ||
      seen.has(item.id) ||
      (item.state !== "open" && item.state !== "snoozed")
    )
      continue;
    seen.add(item.id);
    if (item.state === "open" && deadlineReached(item, now)) due.push(item);
    else items.push(item);
  }
  return { items, due, pendingCount: due.length };
}

function deadlineReached(item: FollowUpItem, now: number) {
  if (!item.due_at) return false;
  const deadline = Date.parse(item.due_at);
  if (!Number.isFinite(deadline) || deadline > now) return false;
  if (!item.due_date_only) return true;
  const zone = item.timezone || "UTC";
  return (
    followUpDate(item.due_at, "en", true, zone) !==
    followUpDate(new Date(now).toISOString(), "en", true, zone)
  );
}

const dates = new Map<string, Intl.DateTimeFormat>();
export function followUpDate(
  value: string,
  locale: string,
  dateOnly = false,
  timeZone?: string
): string {
  const key = JSON.stringify([locale, dateOnly, timeZone]);
  let format = dates.get(key);
  if (!format) {
    try {
      format = new Intl.DateTimeFormat(locale, {
        dateStyle: "long",
        timeStyle: dateOnly ? undefined : "short",
        timeZone: timeZone || undefined,
      });
    } catch {
      format = new Intl.DateTimeFormat(locale, {
        dateStyle: "long",
        timeStyle: dateOnly ? undefined : "short",
      });
    }
    dates.set(key, format);
  }
  return format.format(new Date(value));
}

export function followUpDeadline(date: Date | null, dateOnly: boolean) {
  if (!date) return {};
  const due = new Date(date);
  if (dateOnly) due.setHours(0, 0, 0, 0);
  return {
    due_at: due.toISOString(),
    due_date_only: dateOnly,
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
  };
}
