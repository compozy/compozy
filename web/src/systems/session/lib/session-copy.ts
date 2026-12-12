import { toast } from "@compozy/ui";

export type SessionCopyKind =
  | "Edit"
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
  Edit: "edit",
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

/** Keep an interrupted annotation available without touching the composer or clipboard. */
export function offerQueuedEditCopy(reason: string, annotation: string, canCopy?: () => boolean) {
  return toast.error(reason, {
    action: {
      label: "Copy edit",
      onClick: () => {
        if (!canCopy || canCopy()) void copySessionText(annotation, "Edit");
      },
    },
    closeButton: true,
    duration: Number.POSITIVE_INFINITY,
  });
}

/** Use the same clipboard and toast policy for session actions. */
export async function copySessionText(value: string, kind: SessionCopyKind): Promise<void> {
  const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
  const failure = `Couldn't copy the ${COPY_NOUN[kind]}`;
  if (!clipboard || typeof clipboard.writeText !== "function") {
    toast.error(failure);
    return;
  }
  try {
    await clipboard.writeText(value);
    toast.success(`${kind} copied`);
  } catch {
    toast.error(failure);
  }
}
