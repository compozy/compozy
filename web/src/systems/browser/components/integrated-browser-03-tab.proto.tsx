import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { BrowserScene } from "@/drafts/integrated-browser-shared/window";

export const meta = definePrototype({
  title: "Browser window",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  roles: ["operator", "viewer"],
  states: [
    { id: "ready", label: "Ready" },
    { id: "transfer", label: "Control transfer" },
    { id: "loading", label: "Loading" },
    { id: "failed", label: "Failed navigation" },
    { id: "closed", label: "Closed" },
    { id: "downloads", label: "Two downloads" },
    { id: "popup", label: "Popup request" },
    { id: "pdf", label: "PDF ready" },
    { id: "clipboard", label: "Clipboard request" },
    { id: "agent", label: "Streamed · Atlas is driving" },
    { id: "human", label: "You are driving" },
    { id: "viewer", label: "Another viewer is driving" },
    { id: "desktop", label: "On this computer · Checkout" },
    { id: "devtools", label: "On this computer · Automation paused" },
    { id: "find", label: "Find on page" },
    { id: "remote", label: "Mac Studio · Live" },
    { id: "degraded", label: "Mac Studio · Reduced frame rate" },
    { id: "reconnecting", label: "Mac Studio · Reconnecting" },
    { id: "login", label: "Sign-in requested" },
    { id: "protected", label: "Vault protected · Masked values" },
    { id: "journal", label: "Tab journal" },
    { id: "logs", label: "Console and network logs" },
    { id: "incognito", label: "Incognito · Recording disabled" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <BrowserScene key={state + role} state={state} viewer={role === "viewer"} />;
}
