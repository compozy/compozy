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
>;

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
});

// A batched turn can answer several watches from one session. Only one retains the follow-up.
export function sentReplyRecipients(value: unknown): ReplyRecipient[] {
  if (!Array.isArray(value)) return [];
  const recipients = new Map<string, ReplyRecipient>();
  for (const row of value) {
    const parsed = recipientSchema.safeParse(row);
    if (!parsed.success) continue;
    const recipient = parsed.data;
    const key = replyRecipientKey(recipient);
    if (!recipients.has(key) || recipient.interim) {
      recipients.set(key, recipient);
    }
  }
  return [...recipients.values()];
}
