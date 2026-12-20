import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { startFixture } from "../mocks/browser-start";
import { BrowserStartPage } from "./browser-start-page";

export const meta = definePrototype({
  title: "Browser start",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "idle", label: "Open tabs and sign-in" },
    { id: "empty", label: "First visit" },
    { id: "scale", label: "50 tabs" },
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
