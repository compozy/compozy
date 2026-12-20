import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { downloadFixtures, fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserDownloads } from "./browser-downloads";
export const meta = definePrototype({
  title: "Tab downloads",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  states: [
    { id: "ready", label: "Ready" },
    { id: "empty", label: "Empty" },
    { id: "saving", label: "Saving" },
    { id: "error", label: "Error" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <BrowserDownloads
      items={state === "empty" ? [] : downloadFixtures}
      onSave={fixtureAction}
      onClear={fixtureAction}
      busy={state === "saving"}
      error={state === "error" ? "Download expired." : undefined}
    />
  );
}
