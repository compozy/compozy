import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Surface } from "@compozy/ui";
import { stripFixtures, fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserControlLayer } from "./browser-control-layer";
import { BrowserControlStrip } from "./browser-control-strip";
export const meta = definePrototype({
  title: "Page control",
  spec: "browser-ux",
  surface: "S4",
  route: "/browser/brw_checkout",
  states: [
    { id: "agent", label: "An agent has control" },
    { id: "passive", label: "An agent has control, you can scroll" },
    { id: "layer", label: "Take control at the pointer" },
    { id: "you", label: "You have control" },
    { id: "waiting", label: "You have control, an agent waits" },
    { id: "login", label: "A subagent asks for a sign-in" },
    { id: "devtools", label: "DevTools is open" },
    { id: "viewer", label: "Read-only viewer" },
    { id: "transfer", label: "Control moves" },
    { id: "idle", label: "No agent used the page" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  if (state === "layer")
    return (
      <Surface variant="sunken" size="flush" className="relative h-80 w-full">
        <BrowserControlLayer
          agent="Checkout reviewer"
          defaultPoint={{ x: 240, y: 120 }}
          onTake={fixtureAction}
        />
      </Surface>
    );
  return (
    <BrowserControlStrip
      {...(stripFixtures[state as keyof typeof stripFixtures] ?? stripFixtures.idle)}
      agent="Checkout reviewer"
      onAction={fixtureAction}
      onCancel={fixtureAction}
    />
  );
}
