import { Surface } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { fixtureAction, promptFixtures as fixtures } from "../mocks/browser-window-fixtures";
import {
  BrowserProfileConfirm,
  BrowserFileChooser,
  BrowserPageDialog,
  BrowserPageOptions,
} from "./browser-page-prompt-views";

export const meta = definePrototype({
  title: "Browser page prompts",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  states: [
    { id: "prompt", label: "Page request" },
    { id: "alert", label: "Alert" },
    { id: "beforeunload", label: "Leave page" },
    { id: "auth", label: "Sign in" },
    { id: "unsupported", label: "Open streamed" },
    { id: "refused", label: "Retry sign-in" },
    { id: "pending", label: "Submitting" },
    { id: "conflict", label: "Page changed" },
    { id: "chooser", label: "Choose files" },
    { id: "uploading", label: "Uploading" },
    { id: "failure", label: "Upload failed" },
    { id: "clear", label: "Clear profile" },
    { id: "switch", label: "Move to this computer" },
    { id: "streamed", label: "Move to streamed" },
    { id: "checking", label: "Loading scope" },
    { id: "partial", label: "Partial change" },
    { id: "options", label: "Select an option" },
  ],
});

type PreviewProps = Pick<PrototypeProps, "state">;

function ProfilePreview({ state }: PreviewProps) {
  const checking = state === "checking";
  return (
    <BrowserProfileConfirm
      profile={fixtures.profile}
      count={checking ? undefined : fixtures.count}
      clear={state === "clear"}
      desktop={state === "streamed"}
      pending={false}
      disabled={checking}
      onConfirm={fixtureAction}
      onClose={fixtureAction}
      error={
        state === "partial"
          ? "Some tabs may have changed. Check Browser before you retry."
          : undefined
      }
    />
  );
}

function DialogPreview({ state }: PreviewProps) {
  const auth = ["auth", "unsupported", "refused"].includes(state);
  const dialog = auth
    ? { ...fixtures.auth, message: "https://accounts.example/sign-in" }
    : state === "alert" || state === "beforeunload"
      ? { ...fixtures.dialog, type: state, message: "Your order was saved." }
      : fixtures.dialog;
  return (
    <BrowserPageDialog
      host={fixtures.host}
      onRefresh={fixtureAction}
      busy={state === "pending" || state === "conflict"}
      error={
        state === "conflict"
          ? "The page changed. Refresh to see its current request."
          : state === "refused"
            ? "The page did not accept the answer. Try again."
            : undefined
      }
      auth={auth}
      credentialsAvailable={state !== "unsupported"}
      dialog={dialog}
      onOpenStreamed={state === "unsupported" ? fixtureAction : undefined}
      answer={fixtureAction}
    />
  );
}

export default function Prototype({ state }: PrototypeProps) {
  if (["clear", "switch", "streamed", "checking", "partial"].includes(state))
    return <ProfilePreview state={state} />;
  if (state === "options")
    return (
      <Surface variant="sunken" size="flush" className="relative h-80 w-full">
        <BrowserPageOptions
          menu={fixtures.menu}
          viewport={fixtures.viewport}
          onSelect={fixtureAction}
          onDismiss={fixtureAction}
        />
      </Surface>
    );
  if (["chooser", "uploading", "failure"].includes(state))
    return (
      <BrowserFileChooser
        host={fixtures.host}
        onRefresh={fixtureAction}
        busy={state === "uploading"}
        error={state === "failure" ? "The page did not accept the files." : undefined}
        chooser={fixtures.chooser}
        upload={fixtureAction}
      />
    );
  return <DialogPreview state={state} />;
}
