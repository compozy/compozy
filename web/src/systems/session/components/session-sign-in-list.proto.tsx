import { PageContent } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import type { SessionSignIn } from "../hooks/use-session-sign-in-requests";
import { SESSION_SIGN_IN_STATES } from "../mocks/session-browser-fixtures";
import { SessionSignInList } from "./session-sign-in-list";

export const meta = definePrototype({
  title: "Session sign-in requests",
  spec: "browser-ux",
  surface: "S7",
  route: "/sessions/$id",
  roles: ["operator", "viewer"],
  states: [
    { id: "one", label: "One request" },
    { id: "two", label: "Two requests" },
    { id: "expired", label: "Expired" },
    { id: "elsewhere", label: "Signed in elsewhere" },
    { id: "closed", label: "Tab closed" },
    { id: "ended", label: "One ended, one waits" },
  ],
});

const STATES: Record<string, readonly SessionSignIn[]> = SESSION_SIGN_IN_STATES;
const ignore = () => undefined;

export default function SessionSignInListPrototype({ state, role }: PrototypeProps) {
  return (
    <PageContent density="compact">
      <SessionSignInList
        items={STATES[state] ?? SESSION_SIGN_IN_STATES.one}
        readOnly={role === "viewer"}
        onOpenTab={ignore}
        onDecline={ignore}
        onDismiss={ignore}
      />
    </PageContent>
  );
}
