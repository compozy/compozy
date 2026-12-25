import { getLocale } from "@compozy/i18n";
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

const COPY_MESSAGES = {
  "Session ID": {
    success: m.session_list_session_id_copied,
    failure: m.session_list_copy_session_id_failed,
  },
  "Session IDs": {
    success: m.session_list_session_ids_copied,
    failure: m.session_list_copy_session_ids_failed,
  },
  Title: { success: m.session_list_title_copied, failure: m.session_list_copy_title_failed },
  Titles: { success: m.session_list_titles_copied, failure: m.session_list_copy_titles_failed },
  "Branch name": {
    success: m.session_list_branch_name_copied,
    failure: m.session_list_copy_branch_name_failed,
  },
  "Branch names": {
    success: m.session_list_branch_names_copied,
    failure: m.session_list_copy_branch_names_failed,
  },
  "Pull request link": {
    success: m.session_list_pull_request_link_copied,
    failure: m.session_list_copy_pull_request_link_failed,
  },
  "Pull request links": {
    success: m.session_list_pull_request_links_copied,
    failure: m.session_list_copy_pull_request_links_failed,
  },
  "Subagent ID": {
    success: m.session_list_subagent_id_copied,
    failure: m.session_list_copy_subagent_id_failed,
  },
  "Subagent title": {
    success: m.session_list_subagent_title_copied,
    failure: m.session_list_copy_subagent_title_failed,
  },
  IDs: { success: m.session_list_ids_copied, failure: m.session_list_copy_ids_failed },
} satisfies Record<SessionCopyKind, { success: () => string; failure: () => string }>;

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
  const messages = COPY_MESSAGES[kind];
  if (await tryCopySessionText(value)) toast.success(messages.success({}, { locale: getLocale() }));
  else toast.error(messages.failure({}, { locale: getLocale() }));
}
