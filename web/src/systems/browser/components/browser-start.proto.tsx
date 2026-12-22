import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { startFixture } from "../mocks/browser-start";
import { BrowserStartPage } from "./browser-start-page";

export const meta = definePrototype({
  title: "Browser start",
  spec: "browser-ux",
  surface: "S2",
  route: "/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "idle", label: "Needs you, then the groups of the strip" },
    { id: "empty", label: "Empty Browser" },
    { id: "servers", label: "Empty session Browser with dev servers" },
    { id: "scale", label: "50 tabs" },
    { id: "close-failed", label: "Two tabs could not close" },
    { id: "loading", label: "Loading tabs" },
    { id: "installing", label: "Installing Chromium" },
    { id: "setup", label: "Host setup" },
    { id: "failed", label: "Engine unavailable" },
    { id: "error", label: "Tab list unavailable" },
    { id: "project", label: "Choose a project" },
    { id: "limit", label: "Tab limit" },
  ],
});
export default function Prototype({ state, role }: PrototypeProps) {
  return <BrowserStartPage key={state + role} {...startFixture(state, role === "viewer")} />;
}
