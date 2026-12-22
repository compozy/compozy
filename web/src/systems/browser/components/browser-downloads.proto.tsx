import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { downloadFixtures, downloadStates, fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserDownloads } from "./browser-downloads";
export const meta = definePrototype({
  title: "Downloads",
  spec: "browser-ux",
  surface: "S11",
  route: "/browser/brw_checkout",
  states: [
    { id: "progress", label: "A file downloads" },
    { id: "done", label: "Saved" },
    { id: "failed", label: "The disk is full" },
    { id: "agent", label: "Files that wait for Save" },
    { id: "saving", label: "Saving" },
    { id: "error", label: "The list has an error" },
    { id: "empty", label: "Empty" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <BrowserDownloads
      key={state}
      defaultOpen
      items={state === "empty" ? [] : (downloadStates[state] ?? downloadFixtures)}
      onSave={fixtureAction}
      onCancel={fixtureAction}
      onRetry={fixtureAction}
      onShow={fixtureAction}
      onClear={fixtureAction}
      busy={state === "saving"}
      error={state === "error" ? "Download expired." : undefined}
    />
  );
}
