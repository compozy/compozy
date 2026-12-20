import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { stripFixtures, fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserControlStrip } from "./browser-control-strip";
export const meta = definePrototype({
  title: "Tab control strip",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  states: [
    { id: "idle", label: "Idle" },
    { id: "dormant", label: "Dormant" },
    { id: "agent", label: "Agent" },
    { id: "paused", label: "Paused" },
    { id: "login", label: "Login" },
    { id: "devtools", label: "Devtools" },
    { id: "viewer", label: "Viewer" },
    { id: "transfer", label: "Transfer" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <BrowserControlStrip
      {...(stripFixtures[state as keyof typeof stripFixtures] ?? stripFixtures.idle)}
      agent="Atlas"
      onAction={fixtureAction}
      onCancel={fixtureAction}
    />
  );
}
