import { useState } from "react";
import {
  followUpExpectation,
  isWait,
  type FollowUpCloser,
} from "../lib/companion-follow-up-answer";
import {
  followUpDeadline,
  type CompanionFollowUps,
  type FollowUpAction,
  type FollowUpItem,
} from "../lib/companion-follow-ups";

interface Draft {
  title: string;
  person: string;
  subject: string;
  closes: FollowUpCloser;
  date: Date | null;
  dateOnly: boolean;
}

function initialDraft(item?: FollowUpItem): Draft {
  return {
    title: "",
    person: "",
    subject: "",
    closes: item && isWait(item) ? followUpExpectation(item) : "person",
    date: item?.due_at ? new Date(item.due_at) : null,
    dateOnly: item?.due_date_only ?? false,
  };
}

/** Sends only what changed: a new deadline arms the reminder again, and a new type does not. */
function updateAction(item: FollowUpItem, draft: Draft): FollowUpAction | null {
  const before = initialDraft(item);
  const moved =
    draft.date?.getTime() !== before.date?.getTime() ||
    (draft.date !== null && draft.dateOnly !== before.dateOnly);
  const retyped = draft.closes !== before.closes && draft.closes !== "person";
  if (!moved && !retyped) return null;
  const deadline = draft.date ? followUpDeadline(draft.date, draft.dateOnly) : { clear_due: true };
  return {
    type: "update",
    id: item.id,
    body: { ...(moved ? deadline : {}), ...(retyped ? { expects: draft.closes } : {}) },
  };
}

function addAction(draft: Draft): FollowUpAction | null {
  const title = draft.title.trim();
  if (!title) return null;
  const body = { title, ...followUpDeadline(draft.date, draft.dateOnly) };
  if (draft.closes === "person") return { type: "add", body };
  const person = draft.person.trim();
  const subject = draft.subject.trim();
  if (!person || !subject) return null;
  return {
    type: "add",
    body: {
      ...body,
      kind: "reply",
      owner: "third_party",
      person,
      subject,
      ...(draft.closes === "reply" ? {} : { expects: draft.closes }),
    },
  };
}

export function useFollowUpEditor(
  followUps: CompanionFollowUps,
  onClose: () => void,
  item?: FollowUpItem
) {
  const [draft, setDraft] = useState(() => initialDraft(item));
  const action = item ? updateAction(item, draft) : addAction(draft);
  const disabled = followUps.busy || followUps.readOnly || !action;
  return {
    draft,
    disabled,
    change: (next: Partial<Draft>) => setDraft(current => ({ ...current, ...next })),
    save: async () => {
      if (!action || disabled) return;
      if (await followUps.onAction(action)) onClose();
    },
  };
}
