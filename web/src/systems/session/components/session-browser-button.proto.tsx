import { PageContent } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  SESSION_BROWSER_BUTTON_STATES,
  type SessionBrowserButtonFixture,
} from "../mocks/session-browser-fixtures";
import { SessionBrowserButton } from "./session-browser-button";

export const meta = definePrototype({
  title: "Session Browser button",
  spec: "browser-ux",
  surface: "S6",
  route: "/sessions/$id",
  states: [
    { id: "count", label: "Pages" },
    { id: "one", label: "One page" },
    { id: "empty", label: "No pages" },
    { id: "activity", label: "Agents browse" },
    { id: "attention", label: "Needs you" },
    { id: "dialog", label: "Dialog and file chooser" },
    { id: "sound", label: "Sound" },
    { id: "many", label: "More than 99" },
    { id: "open", label: "Browser open" },
    { id: "unavailable", label: "Tabs could not load" },
    { id: "unknown", label: "Count not known" },
  ],
});

const STATES: Record<string, SessionBrowserButtonFixture> = SESSION_BROWSER_BUTTON_STATES;
const ignore = () => undefined;

export default function SessionBrowserButtonPrototype({ state }: PrototypeProps) {
  const { summary, open = false } = STATES[state] ?? SESSION_BROWSER_BUTTON_STATES.count;
  return (
    <PageContent density="compact">
      <SessionBrowserButton summary={summary} open={open} onToggle={ignore} />
    </PageContent>
  );
}
