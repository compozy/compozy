import { Surface } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { pdfFixture } from "../mocks/browser-pdf";
import { fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserPdfView } from "./browser-pdf-view";
export const meta = definePrototype({
  title: "PDF in the page area",
  spec: "browser-ux",
  surface: "S11",
  route: "/browser/brw_checkout",
  states: [
    { id: "ready", label: "Ready" },
    { id: "loading", label: "Loading" },
    { id: "failed", label: "The PDF did not load" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <Surface size="flush" className="h-dvh w-full overflow-hidden">
      <BrowserPdfView
        name={pdfFixture.name}
        file={state === "ready" ? pdfFixture.file : undefined}
        failed={state === "failed"}
        onDownload={fixtureAction}
        onRetry={fixtureAction}
        onClose={fixtureAction}
      />
    </Surface>
  );
}
