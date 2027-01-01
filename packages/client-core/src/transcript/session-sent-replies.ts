import type { components } from "@compozy/client";
import { z } from "zod";

export type ReplyRecipient = Pick<
  components["schemas"]["SessionReplySent"],
  | "sender_computer_id"
  | "sender_computer_name"
  | "sender_agent_name"
  | "sender_session_id"
  | "sender_workspace_id"
  | "sender_title"
  | "interim"
> &
  Partial<Pick<components["schemas"]["SessionReplySent"], "message_id" | "watch_id" | "turn_id">>;

export function replyRecipientKey(recipient: ReplyRecipient): string {
  return JSON.stringify([
    recipient.sender_computer_id ?? recipient.sender_computer_name ?? "",
    recipient.sender_session_id,
  ]);
}
const recipientSchema = z.object({
  sender_computer_id: z.string().optional(),
  sender_computer_name: z.string().optional(),
  sender_agent_name: z.string().optional(),
  sender_session_id: z.string().trim().min(1),
  sender_workspace_id: z.string(),
  sender_title: z.string(),
  interim: z.boolean(),
  message_id: z.string().optional(),
  watch_id: z.string().optional(),
  turn_id: z.string().optional(),
});

/** Every recorded sent reply on an assistant message, keeping each watch and message link. */
export function sentReplies(value: unknown): ReplyRecipient[] {
  if (!Array.isArray(value)) return [];
  const entries: ReplyRecipient[] = [];
  for (const row of value) {
    const parsed = recipientSchema.safeParse(row);
    if (parsed.success) entries.push(parsed.data);
  }
  return entries;
}

// A batched turn can answer several watches from one session. Only one retains the follow-up.
export function sentReplyRecipients(value: unknown): ReplyRecipient[] {
  const recipients = new Map<string, ReplyRecipient>();
  for (const recipient of sentReplies(value)) {
    const key = replyRecipientKey(recipient);
    if (!recipients.has(key) || recipient.interim) {
      recipients.set(key, recipient);
    }
  }
  return [...recipients.values()];
}
