import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { journalFixture } from "../mocks/browser-journal";
import { BrowserJournalPage } from "./browser-journal-page";

export const meta = definePrototype({
  title: "Journal",
  spec: "integrated-browser",
  surface: "S6",
  route: "/browser/journal",
  roles: ["operator", "viewer"],
  states: [
    { id: "idle", label: "Recent activity" },
    { id: "empty", label: "First visit" },
    { id: "scale", label: "1,000 entries" },
    { id: "run", label: "12 consecutive actions" },
    { id: "loading", label: "Loading entries" },
    { id: "filtered", label: "No matches" },
    { id: "error", label: "Journal unavailable" },
    { id: "stale", label: "Refresh failed" },
    { id: "exporting", label: "Export in progress" },
  ],
});
export default function Prototype({ state, role }: PrototypeProps) {
  return <BrowserJournalPage key={state + role} {...journalFixture(state, role === "viewer")} />;
}
