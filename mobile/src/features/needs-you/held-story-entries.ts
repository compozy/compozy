import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_needs_you";

import { FIXTURE_NOW } from "@/data/fixtures";
import { heldInteraction, type Approval, type HeldAction } from "@/data/held-actions";

import type { NeedsYouEntry } from "./needs-you-store";
import { storyEntry } from "./story-entries";

const created = new Date(+FIXTURE_NOW - 12 * 60_000).toISOString();

export function heldEntry(held: HeldAction): NeedsYouEntry {
  const interaction = heldInteraction(held);
  if (!interaction) throw new Error("The fixture needs an action.");
  return { ...storyEntry({ interaction }), held };
}

export function heldMailEntry(patch: Partial<Approval> = {}) {
  return heldEntry({
    approval: {
      approval_id: "apr_mail",
      session_id: "sess_flaky",
      approval_status: "pending",
      title: "Send a status report",
      reason: "This recipient was not in your request.",
      origin: "hosted_tool",
      tool_id: "mcp__mail__send",
      requested_at: created,
      expires_at: new Date(+FIXTURE_NOW + 2 * 86_400_000).toISOString(),
      editable: [
        {
          path: "/to",
          kind: "email_list",
          label: m.mobile_needs_you_mail_recipient({}, { locale: getLocale() }),
        },
        {
          path: "/body",
          kind: "multiline",
          label: m.mobile_needs_you_mail_message({}, { locale: getLocale() }),
        },
      ],
      input: { to: ["other@example.org"], body: "The release is ready." },
      ...patch,
    },
  });
}

export const uncertainMail = heldEntry({
  operation: {
    id: "op-mail",
    session_id: "sess_flaky",
    instance_id: "agent",
    tool_id: "mcp__mail__send",
    created_at: created,
    state: "uncertain",
    target: "jo@example.org",
    content: "The release is ready.",
  },
});
