import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { windowChrome } from "../mocks/browser-window-fixtures";
import { BrowserChromeBar } from "./browser-chrome-bar";

export const meta = definePrototype({
  title: "Tab toolbar",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  roles: ["operator", "viewer"],
  states: [
    { id: "ready", label: "Default profile" },
    { id: "named", label: "Named profile" },
    { id: "incognito", label: "Incognito" },
    { id: "loading", label: "Loading" },
    { id: "zoom", label: "Page zoom" },
  ],
});
export default function Prototype({ state, role }: PrototypeProps) {
  return (
    <BrowserChromeBar
      {...windowChrome}
      profile={state === "named" ? "Shopping" : state === "incognito" ? "Incognito" : undefined}
      incognito={state === "incognito"}
      zoom={state === "zoom" ? 125 : 100}
      viewer={role === "viewer"}
      locked={role === "viewer"}
      loading={state === "loading"}
    />
  );
}
