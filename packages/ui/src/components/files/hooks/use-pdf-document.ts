import type { PDFDocumentProxy, PDFWorker } from "pdfjs-dist";
import * as React from "react";

type PdfLib = typeof import("pdfjs-dist");

export type PdfLoadState =
  | { status: "loading" }
  | { status: "error" }
  | { status: "ready"; pdf: PDFDocumentProxy; aspect: number };

let libPromise: Promise<{ lib: PdfLib; worker: PDFWorker }> | null = null;

/**
 * pdf.js loads on first use with one worker shared by every preview. Each load passes that
 * worker explicitly, so destroying a document's loading task never tears the shared worker
 * down under the next load.
 */
function loadPdfLib(workerFactory: () => Worker): Promise<{ lib: PdfLib; worker: PDFWorker }> {
  libPromise ??= import("pdfjs-dist").then(lib => ({
    lib,
    worker: lib.PDFWorker.create({ port: workerFactory() }),
  }));
  return libPromise;
}

const LOADING: PdfLoadState = { status: "loading" };

/**
 * The document of `source`. A new source with the same `documentKey` is a new version: the version
 * on screen stays usable until the new one is ready. Any other new source starts from loading.
 */
export function usePdfDocument(
  source: string | Blob,
  workerFactory: () => Worker,
  documentKey: string | Blob = source
): PdfLoadState {
  const [state, setState] = React.useState<{
    source: string | Blob;
    documentKey: string | Blob;
    load: PdfLoadState;
  }>({ source, documentKey, load: LOADING });
  // Destroys the document on screen, which outlives the load of its next version.
  const releaseShownRef = React.useRef<(() => void) | null>(null);
  React.useEffect(
    () => () => {
      releaseShownRef.current?.();
      releaseShownRef.current = null;
    },
    [documentKey]
  );
  React.useEffect(() => {
    let cancelled = false;
    let release: (() => void) | null = null;
    const settle = (load: PdfLoadState) => {
      releaseShownRef.current?.();
      releaseShownRef.current = release;
      release = null;
      setState({ source, documentKey, load });
    };
    void loadPdfLib(workerFactory)
      .then(async ({ lib, worker }) => {
        if (cancelled) return;
        // Wasm decoders would need `wasm-unsafe-eval` under the daemon CSP; the JS paths suffice.
        const input =
          typeof source === "string"
            ? { url: source, withCredentials: true }
            : { data: await source.arrayBuffer() };
        if (cancelled) return;
        const task = lib.getDocument({ ...input, worker, useWasm: false });
        release = () => void task.destroy();
        const pdf = await task.promise;
        if (cancelled) return;
        const first = await pdf.getPage(1);
        const viewport = first.getViewport({ scale: 1 });
        if (!cancelled) settle({ status: "ready", pdf, aspect: viewport.height / viewport.width });
      })
      .catch(() => {
        if (!cancelled) settle({ status: "error" });
      });
    return () => {
      cancelled = true;
      release?.();
    };
  }, [source, workerFactory, documentKey]);
  if (state.documentKey !== documentKey) return LOADING;
  return state.source === source || state.load.status === "ready" ? state.load : LOADING;
}
