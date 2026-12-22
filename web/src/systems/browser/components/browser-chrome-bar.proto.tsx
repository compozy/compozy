import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { addressFixtures, popupFixtures, windowChrome } from "../mocks/browser-window-fixtures";
import { BrowserChromeBar } from "./browser-chrome-bar";

export const meta = definePrototype({
  title: "Page toolbar",
  spec: "browser-ux",
  surface: "S5",
  route: "/browser/brw_checkout",
  roles: ["operator", "viewer"],
  states: [
    { id: "ready", label: "Default profile" },
    { id: "popups", label: "Two pop-ups blocked" },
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
      places={addressFixtures}
      popups={state === "popups" ? popupFixtures : undefined}
      onOpenPopup={windowChrome.reload}
      profile={state === "named" ? "Shopping" : state === "incognito" ? "Incognito" : undefined}
      incognito={state === "incognito"}
      zoom={state === "zoom" ? 125 : 100}
      viewer={role === "viewer"}
      locked={role === "viewer"}
      loading={state === "loading"}
    />
  );
}
