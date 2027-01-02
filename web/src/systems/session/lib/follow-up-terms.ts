import type { OperationRequestBody } from "@/lib/api-contract";

import { followUpExpectation, isWait, type FollowUpCloser } from "./companion-follow-up-answer";
import type { FollowUpItem } from "./companion-follow-ups";

export interface FollowUpDeadline {
  date: Date | null;
  dateOnly: boolean;
}

export function followUpCloser(item: FollowUpItem): FollowUpCloser {
  return isWait(item) ? followUpExpectation(item) : "person";
}

export function itemDeadline(item: FollowUpItem): FollowUpDeadline {
  return { date: item.due_at ? new Date(item.due_at) : null, dateOnly: item.due_date_only };
}

export function sameCloser(left: FollowUpCloser, right: FollowUpCloser): boolean {
  return left === right;
}

/** Without a date, the choice "Date without a time" changes nothing. */
export function sameDeadline(left: FollowUpDeadline, right: FollowUpDeadline): boolean {
  if (left.date?.getTime() !== right.date?.getTime()) return false;
  return left.date === null || left.dateOnly === right.dateOnly;
}

/** A choice of the person, with the value that was on the screen at that time. */
export interface FollowUpEdit<T> {
  value: T;
  seen: T;
}

/**
 * The present value of one field. A change on both sides gives up the choice of the person and
 * shows the new value, so a save never replaces a value that the person did not see.
 */
export function settleEdit<T>(
  edit: FollowUpEdit<T> | undefined,
  now: T,
  same: (left: T, right: T) => boolean
): { value: T; changed: boolean; conflict: boolean } {
  if (!edit) return { value: now, changed: false, conflict: false };
  if (same(edit.value, now)) return { value: edit.value, changed: false, conflict: false };
  return same(edit.seen, now)
    ? { value: edit.value, changed: true, conflict: false }
    : { value: now, changed: false, conflict: true };
}

type UpdateBody = OperationRequestBody<"updateAgentInstanceFollowUp">;

function asksDeadline(body: UpdateBody): boolean {
  return Boolean(body.due_at || body.clear_due);
}

/** True when the request sets what the person can change in the dialog. */
export function setsTerms(body: UpdateBody): boolean {
  return Boolean(body.expects) || asksDeadline(body);
}

/** Another window changed a field that this request also sets, after the person read the item. */
export function termsConflict(seen: FollowUpItem, now: FollowUpItem, body: UpdateBody): boolean {
  if (body.expects) {
    const present = followUpCloser(now);
    if (present !== followUpCloser(seen) && present !== body.expects) return true;
  }
  if (!asksDeadline(body)) return false;
  const present = itemDeadline(now);
  const asked = {
    date: body.due_at ? new Date(body.due_at) : null,
    dateOnly: body.due_date_only ?? false,
  };
  return !sameDeadline(itemDeadline(seen), present) && !sameDeadline(asked, present);
}
