import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { SessionScene } from "../integrated-browser-shared/session";

export const meta = definePrototype({
  title: "Browser in the Dock",
  spec: "integrated-browser",
  surface: "S1",
  route: "/",
  roles: ["operator", "viewer"],
  states: [
    { id: "active", label: "Three live browser tabs" },
    { id: "idle", label: "No live tabs" },
    { id: "attention", label: "Sign-in required" },
    { id: "catalog", label: "App catalog" },
    { id: "search", label: "Search for Browser" },
    { id: "none", label: "No matching commands" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <SessionScene key={state + role} state={state} viewer={role === "viewer"} desktop />;
}
