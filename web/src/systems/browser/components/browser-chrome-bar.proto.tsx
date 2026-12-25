import { definePrototype, type PrototypeProps } from "@protohq/cli";
import {
  addressFixtures,
  chipFixtures,
  popupFixtures,
  windowChrome,
} from "../mocks/browser-window-fixtures";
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
    { id: "stalled", label: "A load that takes more than 10 seconds" },
    { id: "agent", label: "An agent has control" },
    { id: "waiting", label: "You have control, an agent waits" },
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
      locked={role === "viewer" || state === "agent"}
      passive={state === "agent"}
      loading={state === "loading" || state === "stalled"}
      load={
        state === "stalled"
          ? { stage: "stalled", host: "shop.example", onStop: windowChrome.stop }
          : undefined
      }
      control={
        role === "viewer"
          ? chipFixtures.viewer
          : state === "agent"
            ? chipFixtures.passive
            : state === "waiting"
              ? chipFixtures.waiting
              : undefined
      }
    />
  );
}
