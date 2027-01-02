import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { AgentDayCard, AgentInstancePayload } from "@/systems/agent";

import { markSessionNoticeSeen, type NoticeSeenResult } from "../adapters/session-notice-seen-api";

/** One notice of an always-on agent, which the computer forgets after the person saw it. */
export interface SessionNotice {
  /** `report:<id>`, `card:<first report>:<revision>`, or the ID of a direct notice. */
  id: string;
  workspaceId: string;
  sessionId: string;
  computerId?: ComputerId;
  at: string;
  /** The agent whose card shows "New" with this notice. That mark leaves only after the receipt. */
  newItemsOf?: string;
}

type NoticeOwner = Pick<
  AgentInstancePayload,
  "id" | "main_session_id" | "profile_name" | "workspace_id"
>;

/** Only the agents of this profile alert a phone. */
const PHONE_PROFILE = "default";

// The computer puts older notices in one summary, which has its own ID. Two days include the longest
// quiet hours, and keep the history of a conversation from sending a request for each report.
const RECEIPT_WINDOW_MS = 48 * 60 * 60 * 1000;

export function alertsPhone({ profile_name }: { profile_name: string }): boolean {
  return profile_name === PHONE_PROFILE;
}

function ownerNotice(
  owner: NoticeOwner | null | undefined,
  computerId: ComputerId | undefined,
  id: string,
  at: string
): SessionNotice | undefined {
  if (!owner?.main_session_id) return undefined;
  return {
    id,
    workspaceId: owner.workspace_id,
    sessionId: owner.main_session_id,
    computerId,
    at,
  };
}

export function reportNotice(
  owner: NoticeOwner | null | undefined,
  computerId: ComputerId | undefined,
  report: { report_id: string; created_at: string }
): SessionNotice | undefined {
  if (!owner || !alertsPhone(owner)) return undefined;
  return ownerNotice(owner, computerId, `report:${report.report_id}`, report.created_at);
}

/**
 * Each revision of a card is a new notice. A card that no report opened has none. A card with "New"
 * needs its receipt in every profile, and a card without it only stops a phone alert.
 */
export function dayCardNotice(
  owner: NoticeOwner | null | undefined,
  computerId: ComputerId | undefined,
  card: Pick<AgentDayCard, "anchor_report_id" | "revision" | "sections" | "updated_at"> | null
): SessionNotice | undefined {
  if (!owner || !card?.anchor_report_id) return undefined;
  const fresh = card.sections.some(section => section.items.some(item => item.new_at));
  if (!fresh && !alertsPhone(owner)) return undefined;
  const id = `card:${card.anchor_report_id}:${card.revision}`;
  const notice = ownerNotice(owner, computerId, id, card.updated_at);
  return notice && fresh ? { ...notice, newItemsOf: owner.id } : notice;
}

export function sessionNoticeKey({ id, sessionId, computerId }: SessionNotice): string {
  return [normalizeComputerId(computerId), sessionId, id].join("\0");
}

const told = new Set<string>();
const withoutReceipts = new Set<ComputerId>();

/** False when a receipt cannot change an alert or a mark, so nothing needs to watch the notice. */
export function awaitsReceipt(notice: SessionNotice, now: number): boolean {
  return (
    !withoutReceipts.has(normalizeComputerId(notice.computerId)) &&
    !told.has(sessionNoticeKey(notice)) &&
    (Boolean(notice.newItemsOf) || !(now - Date.parse(notice.at) > RECEIPT_WINDOW_MS))
  );
}

/**
 * Sends the receipt one time. A failed request costs one phone alert, so the app stays quiet. It
 * would also keep "New" on a card, so the receipt of such a card can go again.
 */
export async function sendNoticeReceipt(
  notice: SessionNotice,
  now: number
): Promise<NoticeSeenResult | undefined> {
  if (!awaitsReceipt(notice, now)) return undefined;
  told.add(sessionNoticeKey(notice));
  const { id, workspaceId, sessionId, computerId } = notice;
  const result = await markSessionNoticeSeen({
    workspaceId,
    sessionId,
    noticeId: id,
    computerId,
  }).catch(() => "failed" as const);
  if (result === "unsupported") withoutReceipts.add(normalizeComputerId(computerId));
  if (result === "failed" && notice.newItemsOf) told.delete(sessionNoticeKey(notice));
  return result;
}
