import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createDeferred } from "@/test/event-recorder";
import { browserApi } from "../../adapters/browser-api";
import { useBrowserPdf } from "../use-browser-pdf";

const scope = { workspaceId: "orchard", profile: "checkout" };

function openPreview() {
  const client = new QueryClient();
  const view = renderHook((tab: string) => useBrowserPdf(scope, tab, "doc"), {
    initialProps: "tab",
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  return { client, ...view };
}

describe("useBrowserPdf", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should keep the PDF in its own tab and discard the bytes after close", async () => {
    const blob = new Blob(["receipt"], { type: "application/pdf" });
    const read = vi
      .spyOn(browserApi, "pdf")
      .mockResolvedValueOnce(blob)
      .mockResolvedValueOnce(new Blob(["other"]));
    const { result, unmount, rerender, client } = openPreview();
    await waitFor(() => expect(result.current.data).toBe(blob));
    expect(read).toHaveBeenCalledWith(scope, "tab", "doc", expect.any(AbortSignal));
    rerender("other");
    expect(result.current.data).toBeUndefined();
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data).not.toBe(blob);
    unmount();
    await waitFor(() => expect(client.getQueryCache().getAll()).toHaveLength(0));
  });

  it("Should abort a pending read and ignore late bytes when the tab closes", async () => {
    const pending = createDeferred<Blob>();
    const read = vi.spyOn(browserApi, "pdf").mockReturnValue(pending.promise);
    const { unmount, client } = openPreview();
    unmount();
    expect(read.mock.calls[0][3]?.aborted).toBe(true);
    await act(async () => pending.resolve(new Blob(["late"])));
    await waitFor(() => expect(client.getQueryCache().getAll()).toHaveLength(0));
  });

  it("cancels the previous document when a second PDF replaces it in the same tab", async () => {
    const pending = createDeferred<Blob>();
    const receipt = new Blob(["second"], { type: "application/pdf" });
    const read = vi
      .spyOn(browserApi, "pdf")
      .mockReturnValueOnce(pending.promise)
      .mockResolvedValueOnce(receipt);
    const client = new QueryClient();
    const { result, rerender, unmount } = renderHook(
      (doc: string) => useBrowserPdf(scope, "tab", doc),
      {
        initialProps: "first",
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );
    rerender("second");
    await waitFor(() => expect(result.current.data).toBe(receipt));
    expect(read.mock.calls[0][3]?.aborted).toBe(true);
    await act(async () => pending.resolve(new Blob(["first"])));
    expect(result.current.data).toBe(receipt);
    unmount();
  });

  it("Should report an expired document without a retry", async () => {
    const read = vi.spyOn(browserApi, "pdf").mockRejectedValue(new Error("Expired"));
    const { result } = openPreview();
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(read).toHaveBeenCalledTimes(1);
  });
});
