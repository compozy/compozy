import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { BrowserMenuPreview } from "../mocks/browser-menu-preview";

export const meta = definePrototype({
  title: "Browser menus",
  spec: "browser-ux",
  surface: "S9",
  route: "/browser/brw_checkout",
  states: [
    { id: "page", label: "Page" },
    { id: "streamed", label: "Streamed page" },
    { id: "locked", label: "An agent has control" },
    { id: "link", label: "Link" },
    { id: "image", label: "Image" },
    { id: "selection", label: "Selected text" },
    { id: "field", label: "Text field" },
    { id: "tab", label: "Your tab" },
    { id: "agent-tab", label: "Tab of an agent" },
    { id: "group", label: "Agent group" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return <BrowserMenuPreview key={state} state={state} />;
}
