import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { browserTabsFixture } from "../mocks/browser-tabs";
import { BrowserWindowPreview } from "../mocks/browser-window-preview";

export const meta = definePrototype({
  title: "Browser tab strip",
  spec: "browser-ux",
  surface: "S1",
  route: "/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "groups", label: "One group for each agent" },
    { id: "one", label: "One tab" },
    { id: "mine", label: "Only your tabs" },
    { id: "collapsed", label: "Collapsed group · An agent works inside" },
    { id: "collapsed-attention", label: "Collapsed group · Needs you" },
    { id: "marks", label: "Pinned, sound, not viewed, asleep, loading, muted" },
    { id: "overflow", label: "More tabs than the window fits" },
    { id: "long-name", label: "A long session name" },
    { id: "deleted", label: "The session of a group was deleted" },
    { id: "list", label: "All tabs and recently closed" },
    { id: "close-failed", label: "A tab that cannot close returns" },
    { id: "read-only", label: "All profiles · Read-only" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return (
    <BrowserWindowPreview
      key={state + role}
      fixture={browserTabsFixture(state)}
      viewer={role === "viewer"}
    />
  );
}
