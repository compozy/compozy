import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { viewportFixtures } from "../mocks/browser-window-fixtures";
import { BrowserViewportState } from "./browser-viewport-state";
export const meta = definePrototype({
  title: "Tab viewport state",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  states: [
    { id: "dormant", label: "Dormant" },
    { id: "closed", label: "Closed" },
    { id: "failed", label: "Failed" },
    { id: "unavailable", label: "Unavailable" },
    { id: "protected", label: "Protected" },
    { id: "connecting", label: "Connecting" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <BrowserViewportState
      {...(viewportFixtures[state as keyof typeof viewportFixtures] ?? viewportFixtures.closed)}
    />
  );
}
