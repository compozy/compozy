"use client";

import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import type { PDFDocumentProxy } from "pdfjs-dist";
import * as React from "react";

import { cn } from "../../lib/utils";
import { Skeleton } from "../skeleton";
import { useElementWidth } from "./hooks/use-element-width";
import { usePdfDocument } from "./hooks/use-pdf-document";
import { usePdfPage } from "./hooks/use-pdf-page";

export type FilePdfPreviewProps = Omit<React.ComponentProps<"div">, "children"> &
  ({ url: string; blob?: never } | { blob: Blob; url?: never }) & {
    /** Builds the pdf.js worker (`createPdfWorker` from `@compozy/ui/lib/pdf-worker`). */
    workerFactory: () => Worker;
    /** Accessible name of the document region, such as the file name. */
    title: string;
    /**
     * Names the document across its versions. With the same key, a new source loads behind the one
     * on screen and takes its place once it is ready; without a key each source is a new document.
     */
    documentKey?: string;
    /** Percent of the width that fits the pane. */
    zoom?: number;
    /** Rendered when the document cannot be loaded or parsed. */
    fallback?: React.ReactNode;
  };

const PAGE_GAP = 16;
const PAGE_PADDING = 24;
/** Pages stop growing past a comfortable reading width on wide panes. */
const MAX_PAGE_WIDTH = 960;
/** Height over width of an A4 page: the shape that holds the place of a page not read yet. */
const LOADING_PAGE_ASPECT = 1.414;

function PdfPage({
  pdf,
  pageNumber,
  width,
  aspect,
}: {
  pdf: PDFDocumentProxy;
  pageNumber: number;
  width: number;
  aspect: number;
}) {
  const locale = useLocale();
  const { frameRef, canvasRef, near, failed, text, height } = usePdfPage(
    pdf,
    pageNumber,
    width,
    aspect
  );
  // The drawn canvas is decorative; the page's extracted text is what assistive technology reads.
  return (
    <section
      ref={frameRef}
      data-slot="file-pdf-preview-page"
      data-failed={failed || undefined}
      aria-label={m.ui_content_page({ pageNumber }, { locale })}
      className="relative shrink-0 bg-white shadow-sm"
      style={{ width, height }}
    >
      {near && !failed ? <canvas ref={canvasRef} aria-hidden className="block size-full" /> : null}
      {failed ? (
        <p className="flex size-full items-center justify-center text-xs text-muted-foreground">
          {m.ui_content_page_couldnt_be_drawn({ pageNumber }, { locale })}
        </p>
      ) : null}
      {text ? <p className="sr-only whitespace-pre-line">{text}</p> : null}
    </section>
  );
}

/** A PDF rendered with pdf.js: every page stacked at the pane's width, drawn as it nears view. */
function FilePdfPreview({
  url,
  blob,
  workerFactory,
  documentKey,
  title,
  zoom = 100,
  fallback = null,
  className,
  ...props
}: FilePdfPreviewProps) {
  const load = usePdfDocument(blob ?? url, workerFactory, documentKey);
  const [scrollRef, available] = useElementWidth();
  const fitted = Math.min(MAX_PAGE_WIDTH, available);
  const width = Math.round((fitted * zoom) / 100);
  if (load.status === "error") return fallback;
  const pageNumbers =
    load.status === "ready" ? Array.from({ length: load.pdf.numPages }, (_, i) => i + 1) : [];
  return (
    <div
      ref={scrollRef}
      role="document"
      tabIndex={0}
      aria-label={title}
      aria-busy={load.status === "loading"}
      data-slot="file-pdf-preview"
      data-page-count={load.status === "ready" ? load.pdf.numPages : undefined}
      className={cn(
        "flex min-h-0 flex-1 flex-col items-center-safe overflow-auto bg-sunken outline-none focus-visible:shadow-focus-inset",
        className
      )}
      style={{ gap: PAGE_GAP, padding: PAGE_PADDING }}
      {...props}
    >
      {load.status === "ready" && width > 0
        ? pageNumbers.map(pageNumber => (
            <PdfPage
              key={pageNumber}
              pdf={load.pdf}
              pageNumber={pageNumber}
              width={width}
              aspect={load.aspect}
            />
          ))
        : null}
      {load.status === "loading" && width > 0 ? (
        <Skeleton
          aria-hidden
          className="shrink-0 rounded-none"
          style={{ width, height: Math.round(width * LOADING_PAGE_ASPECT) }}
        />
      ) : null}
    </div>
  );
}

export { FilePdfPreview };
