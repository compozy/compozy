import { PageContent } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { BrowserNeedsYouCard } from "@/systems/browser/components/browser-needs-you-card";
import type { BrowserLoginImport } from "@/systems/browser/hooks/use-browser-login-import";
import {
  LOGIN_REQUEST_STATES,
  loginImportFixture,
} from "@/systems/browser/mocks/browser-login-import";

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
    { id: "imported", label: "Completed by an import" },
    { id: "complete", label: "Completed, with no source" },
    { id: "closed", label: "Tab closed" },
    { id: "ended", label: "One ended, one waits" },
    { id: "import-available", label: "Import from Chrome" },
    { id: "import-importing", label: "Import runs" },
    { id: "import-empty", label: "No login in Chrome" },
    { id: "import-denied", label: "macOS access denied" },
    { id: "import-busy", label: "Another import runs" },
    { id: "import-not-loaded", label: "Imported, page did not load" },
  ],
});

const STATES: Record<string, readonly SessionSignIn[]> = SESSION_SIGN_IN_STATES;
const IMPORTS: Record<string, Partial<BrowserLoginImport>> = LOGIN_REQUEST_STATES;
const ignore = () => undefined;

export default function SessionSignInListPrototype({ state, role }: PrototypeProps) {
  const login = IMPORTS[state.replace(/^import-/, "")];
  return (
    <PageContent density="compact">
      <SessionSignInList
        items={STATES[state] ?? SESSION_SIGN_IN_STATES.one}
        readOnly={role === "viewer"}
        renderCard={(_, card) => (
          <BrowserNeedsYouCard
            {...card}
            login={login && role !== "viewer" ? loginImportFixture(login) : undefined}
            pageNotLoaded={state === "import-not-loaded"}
            onImport={ignore}
          />
        )}
        onOpenTab={ignore}
        onDecline={ignore}
        onDismiss={ignore}
      />
    </PageContent>
  );
}
