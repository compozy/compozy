import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { viewportFixtures } from "../mocks/browser-window-fixtures";
import { BrowserViewportState } from "./browser-viewport-state";
export const meta = definePrototype({
  title: "Page area states",
  spec: "browser-ux",
  surface: "S3",
  route: "/browser/brw_checkout",
  states: [
    { id: "waking", label: "A tab wakes" },
    { id: "failed", label: "The page did not load" },
    { id: "elsewhere", label: "The page is in another window" },
    { id: "closed-operator", label: "You closed the tab" },
    { id: "closed-agent", label: "An agent closed the tab" },
    { id: "gone", label: "The tab cannot return" },
    { id: "limit", label: "Too many pages are awake" },
    { id: "unavailable", label: "Unavailable" },
    { id: "protected", label: "Protected" },
    { id: "connecting", label: "Connecting" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <BrowserViewportState
      {...(viewportFixtures[state as keyof typeof viewportFixtures] ??
        viewportFixtures["closed-operator"])}
    />
  );
}
