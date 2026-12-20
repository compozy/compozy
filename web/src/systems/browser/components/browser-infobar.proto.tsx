import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { noticeFixtures, fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserInfobar } from "./browser-infobar";
export const meta = definePrototype({
  title: "Tab infobar",
  spec: "integrated-browser",
  surface: "S2",
  route: "/browser/brw_checkout",
  states: [
    { id: "popup", label: "Popup" },
    { id: "pdf", label: "Pdf" },
    { id: "clipboard", label: "Clipboard" },
    { id: "streamed", label: "Streamed profile" },
    { id: "reconnecting", label: "Reconnecting" },
    { id: "error", label: "Error" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <BrowserInfobar
      {...(noticeFixtures[state as keyof typeof noticeFixtures] ?? noticeFixtures.popup)}
      action={fixtureAction}
      dismiss={fixtureAction}
    />
  );
}
