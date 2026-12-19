import * as m from "@compozy/i18n/messages/session_list";
import { toast } from "@compozy/ui";

export type SessionCopyKind =
  | "Session ID"
  | "Session IDs"
  | "Title"
  | "Titles"
  | "Branch name"
  | "Branch names"
  | "Pull request link"
  | "Pull request links"
  | "Subagent ID"
  | "Subagent title"
  | "IDs";

const COPY_LABEL: Record<SessionCopyKind, () => string> = {
  "Session ID": m.session_list_copy_id,
  "Session IDs": m.session_list_copy_ids,
  Title: m.session_list_copy_title,
  Titles: m.session_list_copy_titles,
  "Branch name": m.session_list_copy_branch,
  "Branch names": m.session_list_copy_branch_names,
  "Pull request link": m.session_list_copy_pull,
  "Pull request links": m.session_list_copy_pulls,
  "Subagent ID": m.session_list_copy_subagent,
  "Subagent title": m.session_list_copy_subagent_title,
  IDs: m.session_list_copy_short_ids,
};

const COPY_NOUN: Record<SessionCopyKind, string> = {
  get "Session ID"() {
    return m.session_list_session_id();
  },
  get "Session IDs"() {
    return m.session_list_session_ids();
  },
  get Title() {
    return m.session_list_title();
  },
  get Titles() {
    return m.session_list_titles();
  },
  get "Branch name"() {
    return m.session_list_branch_name();
  },
  get "Branch names"() {
    return m.session_list_branch_names();
  },
  get "Pull request link"() {
    return m.session_list_pull_request_link();
  },
  get "Pull request links"() {
    return m.session_list_pull_request_links();
  },
  get "Subagent ID"() {
    return m.session_list_subagent_id();
  },
  get "Subagent title"() {
    return m.session_list_subagent_title();
  },
  get IDs() {
    return m.session_list_ids();
  },
};

/** Clipboard access itself can throw, and some hosts expose no clipboard. */
export async function tryCopySessionText(value: string): Promise<boolean> {
  try {
    const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
    if (!clipboard || typeof clipboard.writeText !== "function") return false;
    await clipboard.writeText(value);
    return true;
  } catch {
    return false;
  }
}

/** Use the same clipboard and toast policy for session actions. */
export async function copySessionText(value: string, kind: SessionCopyKind): Promise<void> {
  if (await tryCopySessionText(value))
    toast.success(m.session_list_kind_copied({ kind: COPY_LABEL[kind]() }));
  else toast.error(m.session_list_couldnt_copy_the_value({ value: COPY_NOUN[kind] }));
}
