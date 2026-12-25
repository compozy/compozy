import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { FilePdfPreview } from "../file-pdf-preview";

const getDocument = vi.hoisted(() => vi.fn());
vi.mock("pdfjs-dist", () => ({
  PDFWorker: { create: () => ({}) },
  getDocument,
}));

const workerFactory = vi.fn<() => Worker>();

function loadTask(numPages: number) {
  return {
    destroy: vi.fn(),
    promise: Promise.resolve({
      numPages,
      getPage: async () => ({ getViewport: () => ({ width: 612, height: 792 }) }),
    }),
  };
}

function preview(blob: Blob, zoom?: number) {
  return (
    <FilePdfPreview blob={blob} title="receipt.pdf" zoom={zoom} workerFactory={workerFactory} />
  );
}

/** A pane 648 px wide, where no page comes near enough to draw. */
function stubPane() {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(private readonly notify: ResizeObserverCallback) {}
      observe() {
        // The content box of a pane 648 px wide, without its padding.
        const entry = { contentRect: new DOMRect(24, 24, 600, 480) } as ResizeObserverEntry;
        this.notify([entry], this as unknown as ResizeObserver);
      }
      unobserve() {}
      disconnect() {}
    }
  );
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      observe() {}
      disconnect() {}
    }
  );
}

describe("FilePdfPreview", () => {
  beforeEach(() => {
    getDocument.mockReset();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should load the supplied bytes and release the previous PDF on replacement", async () => {
    const first = loadTask(2);
    const second = loadTask(1);
    getDocument.mockReturnValueOnce(first).mockReturnValueOnce(second);
    const { rerender, unmount } = render(preview(new Blob(["first"])));
    const region = screen.getByRole("document", { name: "receipt.pdf" });
    await waitFor(() => expect(region).toHaveAttribute("data-page-count", "2"));
    expect(new TextDecoder().decode(getDocument.mock.calls[0][0].data)).toBe("first");
    expect(getDocument.mock.calls[0][0]).not.toHaveProperty("url");

    rerender(preview(new Blob(["second"])));
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(region).not.toHaveAttribute("data-page-count");
    expect(first.destroy).toHaveBeenCalledOnce();
    await waitFor(() => expect(region).toHaveAttribute("data-page-count", "1"));
    expect(new TextDecoder().decode(getDocument.mock.calls[1][0].data)).toBe("second");
    unmount();
    expect(second.destroy).toHaveBeenCalledOnce();
  });

  // Invariant: a document that loads is a page-sized placeholder, never an empty pane.
  it("Should hold the place of the first page until the document is ready", async () => {
    stubPane();
    const task = loadTask(1);
    let ready!: () => void;
    const gate = new Promise<void>(resolve => {
      ready = resolve;
    });
    getDocument.mockReturnValueOnce({ ...task, promise: gate.then(() => task.promise) });
    render(preview(new Blob(["slow"])));
    const region = screen.getByRole("document", { name: "receipt.pdf" });
    expect(region.querySelector('[data-slot="skeleton"]')).toHaveStyle({ width: "600px" });
    await waitFor(() => expect(getDocument).toHaveBeenCalledOnce());
    await act(async () => ready());
    expect(await screen.findByRole("region", { name: "Page 1" })).toBeInTheDocument();
    expect(region.querySelector('[data-slot="skeleton"]')).toBeNull();
  });

  // Invariant: a new version of one document never takes the reader's pages away before it is ready.
  it("Should keep the pages of a keyed document until its next version is ready", async () => {
    stubPane();
    const first = loadTask(2);
    const second = loadTask(3);
    let ready!: () => void;
    const gate = new Promise<void>(resolve => {
      ready = resolve;
    });
    getDocument
      .mockReturnValueOnce(first)
      .mockReturnValueOnce({ ...second, promise: gate.then(() => second.promise) })
      .mockImplementationOnce(() => ({
        destroy: vi.fn(),
        promise: Promise.reject(new Error("not a PDF")),
      }));
    const version = (url: string) => (
      <FilePdfPreview
        url={url}
        documentKey="docs/report.pdf"
        title="report.pdf"
        workerFactory={workerFactory}
        fallback={<p>No preview</p>}
      />
    );
    const { rerender } = render(version("/raw/report.pdf?v=1"));
    const page = await screen.findByRole("region", { name: "Page 2" });
    const region = screen.getByRole("document", { name: "report.pdf" });

    // The same source again asks for nothing.
    rerender(version("/raw/report.pdf?v=1"));
    expect(getDocument).toHaveBeenCalledOnce();

    rerender(version("/raw/report.pdf?v=2"));
    await waitFor(() => expect(getDocument).toHaveBeenCalledTimes(2));
    expect(page).toBeInTheDocument();
    expect(region.querySelector('[data-slot="skeleton"]')).toBeNull();
    expect(first.destroy).not.toHaveBeenCalled();
    await act(async () => ready());
    await waitFor(() => expect(region).toHaveAttribute("data-page-count", "3"));
    // The scrolled element and its pages stay mounted, so the reader keeps the place.
    expect(page).toBeInTheDocument();
    expect(first.destroy).toHaveBeenCalledOnce();

    rerender(version("/raw/report.pdf?v=3"));
    expect(await screen.findByText("No preview")).toBeInTheDocument();
    expect(second.destroy).toHaveBeenCalledOnce();
  });

  it("Should scale each page from the width that fits the pane", async () => {
    stubPane();
    getDocument.mockReturnValue(loadTask(1));
    const blob = new Blob(["zoom"]);
    const { rerender } = render(preview(blob));
    const page = await screen.findByRole("region", { name: "Page 1" });
    expect(page).toHaveStyle({ width: "600px" });
    rerender(preview(blob, 150));
    expect(page).toHaveStyle({ width: "900px" });
  });

  // Invariant: the keyboard reaches the scroller, so the arrow and Page keys scroll the pages.
  it("Should make the scrolling document a tab stop", async () => {
    stubPane();
    getDocument.mockReturnValue(loadTask(1));
    render(preview(new Blob(["keyboard"])));
    await screen.findByRole("region", { name: "Page 1" });
    await userEvent.tab();
    expect(screen.getByRole("document", { name: "receipt.pdf" })).toHaveFocus();
  });

  it("Should ignore bytes that become available after the preview closes", async () => {
    const blob = new Blob(["pending"]);
    let finish!: (bytes: ArrayBuffer) => void;
    const pending = new Promise<ArrayBuffer>(resolve => {
      finish = resolve;
    });
    const read = vi.spyOn(blob, "arrayBuffer").mockReturnValue(pending);
    const { unmount } = render(preview(blob));
    await waitFor(() => expect(read).toHaveBeenCalledOnce());
    unmount();
    await act(async () => finish(new ArrayBuffer(1)));
    expect(getDocument).not.toHaveBeenCalled();
  });
});
