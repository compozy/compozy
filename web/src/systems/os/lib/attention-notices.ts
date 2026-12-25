import { toast } from "@compozy/ui";

import {
  closeSystemNotification,
  shownSystemNotificationTags,
} from "./system-notification-channel";

/**
 * Keys of the attention notices the operator can still see. A toast leaves the screen by itself,
 * and its system notification stays, so both channels count.
 */
export function shownAttentionNotices(): string[] {
  return [...new Set([...toast.activeIds().map(String), ...shownSystemNotificationTags()])];
}

/** Withdraws a notice from both channels: a toast and its system notification share one key. */
export function dismissAttentionNotice(key: string): void {
  toast.dismiss(key);
  closeSystemNotification(key);
}
