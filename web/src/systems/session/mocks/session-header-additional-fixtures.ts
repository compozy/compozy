import type { Example } from "./session-header-fixtures";

export const additionalSessions: Pick<
  Example,
  | "id"
  | "title"
  | "answer"
  | "stream"
  | "worktree"
  | "source"
  | "child"
  | "move"
  | "pullRequestState"
  | "seenRequired"
  | "unrestricted"
>[] = [
  {
    id: "new-run",
    title: "Start the staging build",
    stream: "connecting",
    worktree: "pending",
    answer: "The checkout is being prepared.",
  },
  {
    id: "resume",
    title: "Recover the last build log",
    stream: "catching-up",
    pullRequestState: "lookup-pending",
    answer: "The build completed. I am loading the remaining events.",
  },
  {
    id: "paused",
    title: "Check the nightly export",
    stream: "paused",
    pullRequestState: "no-checks",
    answer: "No checks have started on this export.",
  },
  {
    id: "replay",
    title: "Replay the last webhook",
    stream: "disconnected",
    source: { id: "sess-0f532a", kind: "fork", unavailable: true },
    pullRequestState: "stale",
    answer: "The original session is unavailable. This copy still has its last saved response.",
  },
  {
    id: "checkout",
    title: "Inspect the existing checkout",
    worktree: "discovered",
    pullRequestState: "unavailable",
    answer: "The checkout is available. I could not read its pull request.",
  },
  {
    id: "permissions",
    title: "Read the release branch",
    worktree: "error",
    answer: "I could not read the checkout status.",
  },
  {
    id: "checkout-retry",
    title: "Prepare the release checkout",
    worktree: "failed",
    answer: "The worktree creation failed.",
  },
  {
    id: "artifacts",
    title: "Transfer the build artifacts",
    move: "moving",
    answer: "I saved the last build before moving the session.",
  },
  {
    id: "redelivery",
    title: "Resume delivery on the build host",
    move: "waiting",
    answer: "The destination received the session and has not started it yet.",
  },
  {
    id: "schema",
    title: "Resolve schema conflicts",
    pullRequestState: "conflicts",
    child: true,
    answer: "The branch and main both changed the session schema.",
  },
  {
    id: "draft",
    title: "Prepare the pull request",
    pullRequestState: "draft",
    answer: "I opened a draft for the delivery changes.",
  },
  {
    id: "review",
    title: "Address review comments",
    pullRequestState: "changes-requested",
    seenRequired: true,
    answer: "The reviewer asked for a retry limit.",
  },
  {
    id: "ready",
    title: "Verify the release candidate",
    pullRequestState: "ready-to-merge",
    unrestricted: true,
    answer: "All checks passed. The reviewer approved the changes.",
  },
  {
    id: "closed",
    title: "Close the previous proposal",
    pullRequestState: "closed",
    answer: "The pull request closed without a merge.",
  },
  {
    id: "refresh",
    title: "Refresh the pull request",
    pullRequestState: "refreshing",
    answer: "I requested the latest checks.",
  },
  {
    id: "access",
    title: "Check repository access",
    pullRequestState: "incomplete",
    answer: "Repository access is incomplete.",
  },
];
