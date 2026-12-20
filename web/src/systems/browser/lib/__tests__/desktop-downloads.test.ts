import { toast } from "@compozy/ui";
import { expect, it, onTestFinished, vi } from "vitest";
import type { BrowserDesktopBridge } from "../browser-desktop";
import { subscribeDesktopDownloads } from "../desktop-downloads";

it("keeps each transfer's toast until completion or failure after the guest closes", () => {
  onTestFinished(() => {
    vi.restoreAllMocks();
  });
  const progress = vi.spyOn(toast, "info").mockReturnValue("progress");
  const saved = vi.spyOn(toast, "success").mockReturnValue("saved");
  const failed = vi.spyOn(toast, "error").mockReturnValue("failed");
  const unsubscribe = vi.fn();
  const on = vi.fn<BrowserDesktopBridge["on"]>().mockReturnValue(unsubscribe);
  const showDownload = vi.fn<BrowserDesktopBridge["showDownload"]>().mockResolvedValue(undefined);
  const release = subscribeDesktopDownloads(
    {
      authorize: vi.fn(),
      pick: vi.fn(),
      setDisplay: vi.fn(),
      toggleDevTools: vi.fn(),
      on,
      showDownload,
    },
    "tab"
  );
  const [event, receive] = on.mock.calls[0]!;
  expect(event).toBe("download");
  const item = {
    tab_id: "tab",
    download_id: "one",
    filename: "receipt.csv",
    received: 5,
    total: 20,
    state: "progressing",
  };
  receive({ ...item, tab_id: "other" });
  expect(progress).not.toHaveBeenCalled();
  receive(item);
  receive({ ...item, download_id: "two", total: 0 });
  const first = progress.mock.calls[0]?.[1];
  const second = progress.mock.calls[1]?.[1];
  expect(first?.description).toBe("25%");
  expect(second?.description).toBe("5 bytes");
  expect(first?.id).not.toBe(second?.id);
  release();
  receive({ ...item, download_id: "three" });
  expect(progress).toHaveBeenCalledTimes(2);
  receive({ ...item, state: "completed" });
  expect(unsubscribe).not.toHaveBeenCalled();
  const result = saved.mock.calls[0]?.[1];
  expect(result?.id).toBe(first?.id);
  result?.action?.onClick();
  expect(showDownload).toHaveBeenCalledExactlyOnceWith("one");
  receive({ ...item, download_id: "two", state: "failed" });
  expect(failed).toHaveBeenCalledExactlyOnceWith(
    "Could not save receipt.csv to Downloads.",
    expect.objectContaining({ id: second?.id })
  );
  expect(unsubscribe).toHaveBeenCalledOnce();
});
