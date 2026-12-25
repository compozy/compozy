import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { viewportFixtures } from "../mocks/browser-window-fixtures";
import { BrowserViewportState } from "./browser-viewport-state";
export const meta = definePrototype({
  title: "Page area states",
  spec: "browser-ux",
  surface: "S3",
  route: "/browser/brw_checkout",
  states: [
    { id: "waking", label: "A tab wakes" },
    { id: "waiting", label: "The page waits for its server" },
    { id: "waiting-viewer", label: "A viewer sees the wait" },
    { id: "failed", label: "The server refused the connection" },
    { id: "not-found", label: "The site does not exist" },
    { id: "offline", label: "The computer is offline" },
    { id: "timeout", label: "The site took too long" },
    { id: "blocked", label: "A rule blocked the page" },
    { id: "other", label: "Another failure" },
    { id: "certificate", label: "A local certificate" },
    { id: "certificate-pending", label: "The trust is in progress" },
    { id: "certificate-changed", label: "The certificate changed" },
    { id: "certificate-remote", label: "A certificate that a stream cannot trust" },
    { id: "certificate-viewer", label: "A viewer sees the certificate" },
    { id: "elsewhere", label: "The page is in another window" },
    { id: "closed-operator", label: "You closed the tab" },
    { id: "closed-agent", label: "An agent closed the tab" },
    { id: "gone", label: "The tab cannot return" },
    { id: "limit", label: "Too many pages are awake" },
    { id: "unavailable", label: "Unavailable" },
    { id: "protected", label: "Protected" },
    { id: "connecting", label: "Connecting" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <BrowserViewportState
      {...(viewportFixtures[state as keyof typeof viewportFixtures] ??
        viewportFixtures["closed-operator"])}
    />
  );
}
