import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { fixtureAction, promptFixtures as fixtures } from "../mocks/browser-window-fixtures";
import {
  BrowserProfileConfirm,
  BrowserFileChooser,
  BrowserPageDialog,
  BrowserPageOptions,
} from "./browser-page-prompts";

export const meta = definePrototype({
  title: "Browser page prompts",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  states: [
    { id: "prompt", label: "Page request" },
    { id: "auth", label: "Sign in" },
    { id: "unsupported", label: "Credentials unavailable" },
    { id: "pending", label: "Submitting" },
    { id: "conflict", label: "Page changed" },
    { id: "chooser", label: "Choose files" },
    { id: "uploading", label: "Uploading" },
    { id: "failure", label: "Upload failed" },
    { id: "clear", label: "Clear profile" },
    { id: "switch", label: "Switch browser" },
    { id: "checking", label: "Loading scope" },
    { id: "partial", label: "Partial change" },
    { id: "options", label: "Select an option" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  if (["clear", "switch", "checking", "partial"].includes(state))
    return (
      <BrowserProfileConfirm
        profile={fixtures.profile}
        count={state === "checking" ? 0 : fixtures.count}
        clear={state === "clear"}
        pending={false}
        disabled={state === "checking"}
        onConfirm={fixtureAction}
        onClose={fixtureAction}
        error={
          state === "partial"
            ? "Some tabs may have changed. Check Browser before you retry."
            : undefined
        }
      />
    );
  const common = {
    host: fixtures.host,
    onRefresh: fixtureAction,
    busy: ["uploading", "pending", "conflict"].includes(state),
    error:
      state === "conflict"
        ? "The page changed. Refresh to see its current request."
        : state === "failure"
          ? "The page did not accept the files."
          : undefined,
  };
  if (state === "options")
    return (
      <div className="relative h-80 w-full bg-sunken">
        <BrowserPageOptions
          menu={fixtures.menu}
          viewport={fixtures.viewport}
          onSelect={fixtureAction}
          onDismiss={fixtureAction}
        />
      </div>
    );
  if (["chooser", "uploading", "failure"].includes(state))
    return <BrowserFileChooser {...common} chooser={fixtures.chooser} upload={fixtureAction} />;
  const auth = state === "auth" || state === "unsupported";
  return (
    <BrowserPageDialog
      {...common}
      auth={auth}
      credentialsAvailable={state !== "unsupported"}
      dialog={auth ? fixtures.auth : fixtures.dialog}
      answer={fixtureAction}
    />
  );
}
