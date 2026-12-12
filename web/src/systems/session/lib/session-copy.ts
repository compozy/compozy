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

const COPY_NOUN: Record<SessionCopyKind, string> = {
  "Session ID": "session ID",
  "Session IDs": "session IDs",
  Title: "title",
  Titles: "titles",
  "Branch name": "branch name",
  "Branch names": "branch names",
  "Pull request link": "pull request link",
  "Pull request links": "pull request links",
  "Subagent ID": "subagent ID",
  "Subagent title": "subagent title",
  IDs: "IDs",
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
  if (await tryCopySessionText(value)) toast.success(`${kind} copied`);
  else toast.error(`Couldn't copy the ${COPY_NOUN[kind]}`);
}
