import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { SessionScene } from "../integrated-browser-shared/session";

export const meta = definePrototype({
  title: "Session",
  spec: "integrated-browser",
  surface: "S6",
  route: "/agents/atlas/sessions/sess-checkout",
  roles: ["operator", "viewer"],
  states: [
    { id: "screenshot", label: "Screenshot in the session" },
    { id: "no-server", label: "No dev servers" },
    { id: "single", label: "One dev server" },
    { id: "ports", label: "Choose a dev server" },
    { id: "split", label: "Browser split" },
    { id: "attached", label: "Browser annotation attached" },
    { id: "multiple", label: "Two annotations" },
    { id: "inspect", label: "Inspect targets and changes" },
    { id: "missing", label: "Text only · Capture failed" },
    { id: "sent", label: "Sent feedback" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <SessionScene key={state + role} state={state} viewer={role === "viewer"} />;
}
