import { act, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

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

function preview(blob: Blob) {
  return <FilePdfPreview blob={blob} title="receipt.pdf" workerFactory={workerFactory} />;
}

describe("FilePdfPreview", () => {
  beforeEach(() => {
    getDocument.mockReset();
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
