import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { BrowserInfobar } from "@/systems/browser/components/browser-infobar";
import { BrowserScene } from "../browser-ux-shared/browser-scene";
import { useBrowser } from "../browser-ux-shared/hooks/use-browser";
import { CONFIG } from "./fixtures";
import { useState } from "react";

export const meta = definePrototype({
  title: "Browser tabs",
  spec: "browser-ux",
  surface: "S1",
  route: "/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "groups", label: "One group for each agent" },
    { id: "one", label: "One tab in the project's Browser" },
    { id: "mine", label: "Only your tabs" },
    { id: "folded", label: "Folded group · An agent works inside" },
    { id: "folded-attention", label: "Folded group · Needs you" },
    { id: "marks", label: "Pinned, sound, not viewed, asleep, loading, muted" },
    { id: "overflow", label: "More tabs than the window fits" },
    { id: "long-name", label: "A long session name" },
    { id: "drag", label: "Move a tab in its group" },
    { id: "list", label: "All tabs and recently closed" },
    { id: "close-failed", label: "A tab could not close and returned" },
    { id: "streamed", label: "Pages of another computer" },
    { id: "read-only", label: "All profiles · Read-only" },
  ],
});

const NOTICES = {
  "close-failed": { text: "Order confirmed · Northstar could not close.", label: "Try again" },
  streamed: { text: "This page streams from mac-studio." },
};

function BrowserTabs({ state, viewer }: { state: string; viewer: boolean }) {
  const config = CONFIG[state] ?? CONFIG.groups!;
  const browser = useBrowser(config.browser, config.recentlyClosed);
  const [notice, setNotice] = useState(config.notice);
  return (
    <BrowserScene
      browser={browser}
      project={config.project}
      session={config.session}
      signIns={config.signIns}
      strip={config.strip}
      readOnly={viewer || state === "read-only"}
      toolbarProps={
        state === "streamed" ? { remote: true, desktop: false, canUseDesktop: false } : undefined
      }
      notices={
        notice ? (
          <BrowserInfobar
            {...NOTICES[notice]}
            action={() => {
              browser.close(["confirm"]);
              setNotice(undefined);
            }}
            dismiss={() => setNotice(undefined)}
          />
        ) : null
      }
    />
  );
}

export default function Prototype({ state, role }: PrototypeProps) {
  return <BrowserTabs key={state + role} state={state} viewer={role === "viewer"} />;
}
