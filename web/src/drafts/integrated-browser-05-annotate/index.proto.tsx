import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { AnnotationScene } from "../integrated-browser-shared/annotation";

export const meta = definePrototype({
  title: "Browser annotation",
  spec: "integrated-browser",
  surface: "S4",
  route: "/browser/brw_checkout",
  roles: ["operator", "viewer"],
  states: [
    { id: "selected", label: "PayButton · Review checkout" },
    { id: "hover", label: "Hover · Element and component" },
    { id: "multiple", label: "Shift-select two elements" },
    { id: "marquee", label: "Marquee selection" },
    { id: "draw", label: "Freehand feedback" },
    { id: "styles", label: "Live style preview" },
    { id: "recording", label: "Voice dictation" },
    { id: "transcribing", label: "Transcribing feedback" },
    { id: "voice-error", label: "Retry failed dictation" },
    { id: "no-session", label: "Start a session with feedback" },
    { id: "capture-failed", label: "Target outside the viewport" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <AnnotationScene key={state + role} state={state} viewer={role === "viewer"} />;
}
