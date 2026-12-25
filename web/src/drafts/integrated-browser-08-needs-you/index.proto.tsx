import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { SessionScene } from "../integrated-browser-shared/session";

export const meta = definePrototype({
  title: "Needs you",
  spec: "integrated-browser",
  surface: "S7",
  route: "/agents/atlas/sessions/sess-checkout",
  roles: ["operator", "viewer"],
  states: [
    { id: "pending", label: "Sign-in requested" },
    { id: "captcha", label: "Human verification required" },
    { id: "resolved", label: "Signed in · Request cleared" },
    { id: "canceled", label: "Canceled · Request cleared" },
    { id: "expired", label: "Expired · Request cleared" },
    { id: "interrupted", label: "Interrupted · Request cleared" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <SessionScene key={state + role} state={state} viewer={role === "viewer"} attention />;
}
