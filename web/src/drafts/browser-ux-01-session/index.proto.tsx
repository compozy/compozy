import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { SessionScene } from "./session-scene";

export const meta = definePrototype({
  title: "Session and its Browser",
  spec: "browser-ux",
  surface: "S6",
  route: "/agents/atlas/sessions/sess-checkout",
  roles: ["operator", "viewer"],
  states: [
    { id: "background", label: "Subagents open pages in the background" },
    { id: "split", label: "Browser open beside the conversation" },
    { id: "agent-shows", label: "An agent shows a page while you write" },
    { id: "elsewhere", label: "You are in another session" },
    { id: "sign-in", label: "A subagent needs you to sign in" },
    { id: "two-sign-ins", label: "Two sign-in requests" },
    { id: "sign-in-expired", label: "Sign-in request expired" },
    { id: "sign-in-done", label: "Signed in from another window" },
    { id: "steps", label: "Browser steps in the conversation" },
    { id: "finished", label: "Subagents finished · Tabs asleep" },
    { id: "sound", label: "A hidden tab plays sound" },
    { id: "many", label: "More than 99 tabs" },
    { id: "empty", label: "No tabs" },
    { id: "unavailable", label: "Tabs could not load" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <SessionScene key={state + role} state={state} viewer={role === "viewer"} />;
}
