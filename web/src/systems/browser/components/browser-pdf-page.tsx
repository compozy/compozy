import { useBrowserPdf } from "../hooks/use-browser-pdf";
import { saveBrowserFile } from "../lib/browser-download";
import type { BrowserScope } from "../types";
import { BrowserPdfView } from "./browser-pdf-view";

interface BrowserPdfPageProps {
  scope: BrowserScope;
  tabId: string;
  document: { id: string; name: string };
  onClose: () => void;
}

/** Shows a PDF of the page over the page area, with the bytes that the page received. */
export function BrowserPdfPage({ scope, tabId, document, onClose }: BrowserPdfPageProps) {
  const pdf = useBrowserPdf(scope, tabId, document.id);
  return (
    <div className="absolute inset-0 z-20">
      <BrowserPdfView
        name={document.name}
        file={pdf.data}
        failed={pdf.isError && !pdf.isFetching}
        onDownload={() => {
          if (pdf.data) saveBrowserFile(pdf.data, document.name);
        }}
        onRetry={() => void pdf.refetch()}
        onClose={onClose}
      />
    </div>
  );
}
