import type { components } from "@compozy/client";
import { z } from "zod";

export type ReplyRecipient = Pick<
  components["schemas"]["SessionReplySent"],
  "sender_session_id" | "sender_workspace_id" | "sender_title" | "interim"
>;

const recipientSchema = z.object({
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
    if (!recipients.has(recipient.sender_session_id) || recipient.interim) {
      recipients.set(recipient.sender_session_id, recipient);
    }
  }
  return [...recipients.values()];
}
