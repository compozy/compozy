import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { closeFailures, noticeFixtures, fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserClipboardNotice, BrowserCloseNotice, BrowserInfobar } from "./browser-infobar";
export const meta = definePrototype({
  title: "Tab infobar",
  spec: "browser-ux",
  surface: "S11",
  route: "/browser/brw_checkout",
  states: [
    { id: "popup", label: "Popup" },
    { id: "pdf", label: "Pdf" },
    { id: "clipboard", label: "Clipboard" },
    { id: "clipboard-refused", label: "The browser refused the clipboard" },
    { id: "close-failed", label: "A tab could not close" },
    { id: "close-failed-many", label: "Tabs could not close" },
    { id: "streamed", label: "Streamed tab" },
    { id: "reconnecting", label: "Reconnecting" },
    { id: "error", label: "Error" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  if (state === "clipboard-refused")
    return <BrowserClipboardNotice onCopy={fixtureAction} onDismiss={fixtureAction} />;
  if (state === "close-failed" || state === "close-failed-many")
    return (
      <BrowserCloseNotice
        titles={state === "close-failed" ? closeFailures.slice(0, 1) : closeFailures}
        onRetry={fixtureAction}
        onDismiss={fixtureAction}
      />
    );
  return (
    <BrowserInfobar
      {...(noticeFixtures[state as keyof typeof noticeFixtures] ?? noticeFixtures.popup)}
      action={fixtureAction}
      dismiss={fixtureAction}
    />
  );
}
