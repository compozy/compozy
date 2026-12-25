import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { BrowserSettings } from "../integrated-browser-shared/settings";

export const meta = definePrototype({
  title: "Browser settings",
  spec: "integrated-browser",
  surface: "S8",
  route: "/settings/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "healthy", label: "Engine installed · Browser profiles" },
    { id: "installing", label: "Installing Chromium" },
    { id: "setup", label: "Linux · Host setup required" },
    { id: "limit", label: "24 named browser profiles" },
    { id: "clear", label: "Confirm cookie and cache removal" },
    { id: "delete", label: "Delete browser profile" },
    { id: "policy", label: "No approved origins" },
    { id: "disabled", label: "Cookie import disabled by policy" },
    { id: "discovering", label: "Discover local profiles" },
    { id: "source", label: "Choose source and destination" },
    { id: "consent", label: "Review one-time access" },
    { id: "importing", label: "Import in progress" },
    { id: "summary", label: "Imported cookies and skipped hosts" },
    { id: "denied", label: "Keychain access denied" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <BrowserSettings key={state + role} state={state} viewer={role === "viewer"} />;
}
