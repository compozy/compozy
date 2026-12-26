import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { toast } from "@compozy/ui";
import { expect, it, onTestFinished, vi } from "vitest";
import type { BrowserDesktopBridge } from "../browser-desktop";
import { browserDownloadsStore } from "../../stores/browser-downloads-store";
import { browserTabKey } from "../../stores/browser-tab-view-store";
import { subscribeDesktopDownloads } from "../desktop-downloads";

it("lists each transfer of a tab, and reports the result of a tab that closed", () => {
  onTestFinished(() => {
    vi.restoreAllMocks();
    browserDownloadsStore.trigger.scopeEvicted();
  });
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
  const key = browserTabKey({ computerId: "local" }, "tab");
  const files = () => browserDownloadsStore.getSnapshot().context.rows[key] ?? [];
  const item = {
    tab_id: "tab",
    download_id: "one",
    filename: "receipt.csv",
    received: 5,
    total: 20,
    state: "progressing",
  };
  receive({ ...item, tab_id: "other" });
  expect(files()).toEqual([]);
  receive(item);
  receive({ ...item, download_id: "two", total: 0 });
  receive({ ...item, received: 15 });
  expect(files()).toEqual([
    { id: "two", name: "receipt.csv", size: undefined, received: 5, status: "progress" },
    { id: "one", name: "receipt.csv", size: 20, received: 15, status: "progress" },
  ]);
  receive({ ...item, download_id: "three", state: "completed" });
  expect(files()[0]).toMatchObject({ id: "three", status: "done" });
  receive({ ...item, download_id: "three", state: "kept" });
  expect(files()[0]).toMatchObject({ id: "three", status: "kept" });
  receive({ ...item, download_id: "stopped" });
  expect(files()[0]).toMatchObject({ id: "stopped", status: "progress" });
  receive({ ...item, download_id: "stopped", state: "cancelled" });
  expect(files().map(({ id }) => id)).toEqual(["three", "two", "one"]);
  expect(saved).not.toHaveBeenCalled();
  release();
  receive({ ...item, download_id: "four" });
  expect(files()).toHaveLength(3);
  receive({ ...item, state: "completed" });
  expect(unsubscribe).not.toHaveBeenCalled();
  saved.mock.calls[0]?.[1]?.action?.onClick();
  expect(showDownload).toHaveBeenCalledExactlyOnceWith("one");
  receive({ ...item, download_id: "two", state: "failed" });
  expect(failed).toHaveBeenCalledExactlyOnceWith(
    "Could not save receipt.csv to Downloads.",
    expect.objectContaining({ id: "browser-download-two" })
  );
  expect(unsubscribe).toHaveBeenCalledOnce();
});

it("reports the transfer deadline in the list and after the tab closes", () => {
  const previous = getLocalePreference();
  onTestFinished(() => {
    vi.restoreAllMocks();
    browserDownloadsStore.trigger.scopeEvicted();
    setLocalePreference(previous);
  });
  const failed = vi.spyOn(toast, "error").mockReturnValue("failed");
  const on = vi.fn<BrowserDesktopBridge["on"]>().mockReturnValue(vi.fn());
  const release = subscribeDesktopDownloads(
    {
      authorize: vi.fn(),
      pick: vi.fn(),
      setDisplay: vi.fn(),
      toggleDevTools: vi.fn(),
      on,
      showDownload: vi.fn(),
    },
    "tab"
  );
  const [, receive] = on.mock.calls[0]!;
  const item = { tab_id: "tab", download_id: "one", filename: "report.pdf", received: 1, total: 3 };
  setLocalePreference("en");
  receive({ ...item, state: "failed", reason: "expired" });
  const key = browserTabKey({}, "tab");
  expect(browserDownloadsStore.getSnapshot().context.rows[key]?.[0]).toMatchObject({
    status: "failed",
    error: "The download reached the 30-minute limit. Start it again.",
  });
  expect(failed).not.toHaveBeenCalled();
  receive({ ...item, download_id: "two", state: "progressing" });
  release();
  setLocalePreference("pt-BR");
  receive({ ...item, download_id: "two", state: "failed", reason: "expired" });
  expect(failed).toHaveBeenCalledExactlyOnceWith(
    "O download atingiu o limite de 30 minutos. Inicie-o novamente.",
    expect.objectContaining({ id: "browser-download-two" })
  );
});
