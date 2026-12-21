import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserFindView } from "./browser-find-view";
export const meta = definePrototype({
  title: "Find on page",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  states: [
    { id: "empty", label: "Empty" },
    { id: "match", label: "Results" },
    { id: "missing", label: "No match" },
    { id: "failed", label: "Unavailable" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <BrowserFindView
      text={state === "empty" ? "" : "Pay"}
      result={
        state === "missing"
          ? "No match"
          : state === "match"
            ? "1/3"
            : state === "failed"
              ? "Find unavailable"
              : ""
      }
      onMove={fixtureAction}
      onChange={fixtureAction}
      onClose={fixtureAction}
    />
  );
}
