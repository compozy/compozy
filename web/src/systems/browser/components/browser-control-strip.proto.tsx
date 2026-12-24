import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Surface } from "@compozy/ui";
import { chipFixtures, stripFixtures, fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserControlChip } from "./browser-control-chip";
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
    { id: "other-person", label: "Another person has control" },
    { id: "transfer", label: "Control moves" },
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
  if (state === "login" || state === "devtools")
    return (
      <BrowserControlStrip
        {...stripFixtures[state]}
        agent="Checkout reviewer"
        onAction={fixtureAction}
        onCancel={fixtureAction}
      />
    );
  return (
    <Surface size="flush" className="@container/browser-bar flex h-10 w-full items-center px-3">
      <BrowserControlChip chip={chipFixtures[state as keyof typeof chipFixtures]} />
    </Surface>
  );
}
