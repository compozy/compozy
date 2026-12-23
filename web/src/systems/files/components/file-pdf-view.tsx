import type { ReactNode } from "react";

import { FilePdfPreview } from "@compozy/ui";
import { createPdfWorker } from "@compozy/ui/lib/pdf-worker";

/**
 * The PDF branch, loaded on demand: pdf.js and its worker stay out of the Files bundle until a
 * PDF opens.
 */
export function FilePdfView({
  url,
  documentKey,
  title,
  fallback,
}: {
  url: string;
  /** The same for every version of the file, so a changed file keeps the page and zoom. */
  documentKey: string;
  title: string;
  fallback: ReactNode;
}) {
  return (
    <FilePdfPreview
      url={url}
      documentKey={documentKey}
      workerFactory={createPdfWorker}
      title={title}
      fallback={fallback}
      data-testid="file-viewer-pdf"
    />
  );
}
