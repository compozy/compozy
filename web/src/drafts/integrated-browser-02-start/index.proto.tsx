import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { BrowserScene } from "../integrated-browser-shared/window";

export const meta = definePrototype({
  title: "Browser start",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "idle", label: "Live browser tabs, dev servers and recent URLs" },
    { id: "empty", label: "First visit · No history" },
    { id: "installing", label: "Installing Chromium" },
    { id: "setup", label: "Linux · AppArmor setup required" },
    { id: "loading", label: "Loading checkout" },
    { id: "restoring", label: "Restoring a saved tab" },
    { id: "blocked", label: "Blocked address" },
    { id: "unreachable", label: "Dev server unavailable" },
    { id: "retrying", label: "Recovering a crashed page" },
    { id: "crash", label: "Manual reload after three attempts" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <BrowserScene key={state + role} state={state} viewer={role === "viewer"} mode="start" />;
}
