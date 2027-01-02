import { useState } from "react";
import type { FollowUpCloser } from "../lib/companion-follow-up-answer";
import {
  followUpDeadline,
  type CompanionFollowUps,
  type FollowUpAction,
  type FollowUpItem,
} from "../lib/companion-follow-ups";
import {
  followUpCloser,
  itemDeadline,
  sameCloser,
  sameDeadline,
  settleEdit,
  type FollowUpDeadline,
  type FollowUpEdit,
} from "../lib/follow-up-terms";

interface Draft extends FollowUpDeadline {
  title: string;
  person: string;
  subject: string;
  closes: FollowUpCloser;
}

/** Only what the person changed. The item gives each other value, also after a refresh. */
interface Edits {
  title?: string;
  person?: string;
  subject?: string;
  closes?: FollowUpEdit<FollowUpCloser>;
  deadline?: FollowUpEdit<FollowUpDeadline>;
}

const NO_DEADLINE: FollowUpDeadline = { date: null, dateOnly: false };

function resolveDraft(edits: Edits, item?: FollowUpItem) {
  const terms = {
    closes: item ? followUpCloser(item) : ("person" as const),
    deadline: item ? itemDeadline(item) : NO_DEADLINE,
  };
  const closes = settleEdit<FollowUpCloser>(edits.closes, terms.closes, sameCloser);
  const deadline = settleEdit(edits.deadline, terms.deadline, sameDeadline);
  const draft: Draft = {
    title: edits.title ?? "",
    person: edits.person ?? "",
    subject: edits.subject ?? "",
    closes: closes.value,
    ...deadline.value,
  };
  return { terms, closes, deadline, draft };
}

type Resolved = ReturnType<typeof resolveDraft>;

/** Keeps each choice together with the value that the person saw when they made it. */
function editsAfter(
  current: Edits,
  { closes, date, dateOnly, ...words }: Partial<Draft>,
  { terms, draft }: Resolved
): Edits {
  const next = { ...current, ...words };
  if (closes !== undefined) next.closes = { value: closes, seen: terms.closes };
  if (date !== undefined || dateOnly !== undefined) {
    next.deadline = {
      value: {
        date: date === undefined ? draft.date : date,
        dateOnly: dateOnly ?? draft.dateOnly,
      },
      seen: terms.deadline,
    };
  }
  return next;
}

/** Sends only what changed: a new deadline arms the reminder again, and a new type does not. */
function updateAction(
  item: FollowUpItem,
  { closes, deadline, draft }: Resolved
): FollowUpAction | null {
  // An item without the field is of an older computer, which ignores what the request expects.
  const retyped = closes.changed && closes.value !== "person" && Boolean(item.expects);
  if (!deadline.changed && !retyped) return null;
  const due = draft.date ? followUpDeadline(draft.date, draft.dateOnly) : { clear_due: true };
  return {
    type: "update",
    id: item.id,
    body: { ...(deadline.changed ? due : {}), ...(retyped ? { expects: closes.value } : {}) },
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
  const [edits, setEdits] = useState<Edits>({});
  // The panel keeps the result of its last save, which can be of another item.
  const [saved, setSaved] = useState(false);
  const resolved = resolveDraft(edits, item);
  const action = item ? updateAction(item, resolved) : addAction(resolved.draft);
  const failure = saved && !followUps.busy ? followUps.saveFailure : null;
  const repeatable = followUps.answerRules === true;
  // An older computer can already have this item, and a second Add would create it again.
  const held = !item && (failure === "rule_ignored" || (failure === "unknown" && !repeatable));
  const disabled = followUps.busy || followUps.readOnly || held || !action;
  return {
    draft: resolved.draft,
    conflicts: { closes: resolved.closes.conflict, deadline: resolved.deadline.conflict },
    disabled,
    failure,
    repeatable,
    change: (next: Partial<Draft>) => setEdits(current => editsAfter(current, next, resolved)),
    save: async () => {
      if (!action || disabled) return;
      if (await followUps.onAction(action)) onClose();
      else setSaved(true);
    },
  };
}
