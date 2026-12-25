import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { SessionExample } from "./session-example";

export const meta = definePrototype({
  title: "Session header",
  route: "/sessions/$id",
  roles: ["operator", "viewer"],
  states: [
    { id: "a-open", label: "Open PR · Five checks pending" },
    { id: "forked", label: "Forked from another session" },
    { id: "a-actions", label: "Session actions · Changes and Stop" },
    { id: "a-merged", label: "Switched agents · Merged PR" },
    { id: "continued", label: "Continued with another agent · Branch only" },
    { id: "linked", label: "Multiple linked PRs · Review needed" },
    { id: "handoff", label: "Move to another computer · Review" },
    { id: "connection", label: "Reconnecting · Failing checks" },
    { id: "missing", label: "Missing worktree · Unrestricted access" },
    { id: "a-offline", label: "Offline computer · Long title" },
    { id: "archive", label: "Archived session · Unarchive" },
    { id: "always", label: "Always-on agent · Mark as seen" },
    { id: "user", label: "User session · No file access" },
    { id: "a-local", label: "Local session · No linked work" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <SessionExample key={state + role} state={state} viewer={role === "viewer"} />;
}
