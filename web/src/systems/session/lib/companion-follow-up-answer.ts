import type { FollowUpItem } from "./companion-follow-ups";

/** What closes a wait. `item` is an answer with the expected file. */
export type FollowUpExpectation = "approval" | "reply" | "item";

/** The same choice in the dialog, where a commitment closes only by hand. */
export type FollowUpCloser = FollowUpExpectation | "person";

/** A computer without the field keeps the old rule, where each reply closes the wait. */
export function followUpExpectation(item: FollowUpItem): FollowUpExpectation {
  return item.expects === "approval" || item.expects === "item" ? item.expects : "reply";
}

export function isWait(item: FollowUpItem): boolean {
  return item.kind === "reply";
}

/** Without these fields, no check can find the answer. */
export function followUpHasSource(item: FollowUpItem): boolean {
  return Boolean(item.source_tool && item.source_account && (item.source_ref || item.subject));
}

/** Why the last message kept the wait open. */
export type FollowUpAnswerReason =
  | "refused"
  | "unreadable"
  | "no_file"
  | "names_none"
  | "not_approval";

export interface FollowUpAnswer {
  reason: FollowUpAnswerReason;
  text: string;
  at?: string;
}

/** The last message that arrived and did not close the wait. */
export function followUpAnswer(
  item: FollowUpItem,
  others: readonly FollowUpItem[]
): FollowUpAnswer | null {
  if (!item.answer_message_id || item.answer_verdict === "accepted") return null;
  const answer = { text: item.answer_text?.trim() ?? "", at: item.answer_at ?? undefined };
  if (item.expects === "item") return { ...answer, reason: "no_file" };
  if (!answer.text) return { ...answer, reason: "unreadable" };
  if (item.answer_verdict === "refused") return { ...answer, reason: "refused" };
  const shared = others.some(other => sharesApprovalThread(item, other));
  return { ...answer, reason: shared ? "names_none" : "not_approval" };
}

/** Two approvals of one person in one thread need an answer that names one of them. */
function sharesApprovalThread(item: FollowUpItem, other: FollowUpItem): boolean {
  if (other.id === item.id || other.expects !== "approval") return false;
  if (other.source_account !== item.source_account || !sameText(other.person, item.person)) {
    return false;
  }
  if ((other.source_ref ?? "") !== (item.source_ref ?? "")) return false;
  return Boolean(item.source_ref) || sameText(other.subject, item.subject);
}

function sameText(left = "", right = ""): boolean {
  return left.toLowerCase() === right.toLowerCase();
}
