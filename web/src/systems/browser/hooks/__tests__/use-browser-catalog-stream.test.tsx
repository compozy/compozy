import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { browserApi } from "../../adapters/browser-api";
import { browserKeys } from "../../lib/query-keys";
import { BROWSER_RECOVERY_INTERVAL_MS } from "../../lib/query-options";
import { browserTabFixture, browserTabPageFixture } from "../../mocks/browser-wire-fixtures";
import { useBrowserHomeTabs } from "../use-browser-home";

/**
 * Suite: the live Browser lists.
 *
 * Invariant: every list of a scope shares one stream and polls only while that stream is down.
 * An event rereads the lists of the Browsers it names, and only those that are behind it. A read
 * that is older than the list on screen never replaces it.
 */

const opened = vi.hoisted(() => [] as { url: string; closed: boolean; source: EventTarget }[]);
vi.mock("@/lib/ticketed-event-source", async importOriginal => ({
  ...(await importOriginal<typeof import("@/lib/ticketed-event-source")>()),
  createStreamEventSource: (url: string) => {
    const entry = { url, closed: false, source: new EventTarget() };
    opened.push(entry);
    return Object.assign(entry.source, { close: () => (entry.closed = true) });
  },
}));

const scope = { workspaceId: "ws_a", profile: "work" };
const positions = { epoch: "one", seq: 5 };

function listed(home: string) {
  return vi.mocked(browserApi.list).mock.calls.filter(([, filters]) => filters?.session_id === home)
    .length;
}

function emit(name: string, payload: unknown = {}) {
  act(() => {
    opened.at(-1)?.source.dispatchEvent(new MessageEvent(name, { data: JSON.stringify(payload) }));
  });
}

function change(seq: number, home: string, previous?: string) {
  positions.seq = seq;
  emit("browser_catalog_changed", {
    catalog: { epoch: positions.epoch, seq },
    kind: "upserted",
    workspace_id: "ws_a",
    profile_id: "p_work",
    tab_id: "brw_moved",
    home_session_id: home,
    ...(previous === undefined ? {} : { previous_home_session_id: previous }),
  });
}

async function openLists() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = renderHook(
    () => ({
      first: useBrowserHomeTabs(scope, "ses_1"),
      second: useBrowserHomeTabs(scope, "ses_2"),
    }),
    {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    }
  );
  await vi.waitFor(() => {
    expect(listed("ses_1")).toBe(1);
    expect(listed("ses_2")).toBe(1);
  });
  await act(async () => {});
  return { client, ...view };
}

describe("Browser catalog stream", () => {
  beforeEach(() => {
    opened.length = 0;
    Object.assign(positions, { epoch: "one", seq: 5 });
    vi.stubGlobal("EventSource", EventTarget);
    vi.spyOn(browserApi, "list").mockImplementation(async (_scope, filters) =>
      browserTabPageFixture(
        [
          browserTabFixture({
            tab_id: `brw_of_${filters?.session_id}`,
            home_session_id: filters?.session_id,
          }),
        ],
        { catalog: { ...positions } }
      )
    );
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("shares one stream between the lists and polls only while it is down", async () => {
    vi.useFakeTimers();
    const { unmount } = await openLists();
    expect(opened).toHaveLength(1);
    expect(opened[0]?.url).toContain("/api/browsers/catalog-stream");
    expect(opened[0]?.url).toContain("workspace_id=ws_a");
    expect(opened[0]?.url).toContain("profile=work");

    emit("ready", { catalog: positions });
    await act(() => vi.advanceTimersByTimeAsync(BROWSER_RECOVERY_INTERVAL_MS * 2));
    expect(listed("ses_1")).toBe(1);

    act(() => void opened[0]?.source.dispatchEvent(new Event("error")));
    await act(() => vi.advanceTimersByTimeAsync(BROWSER_RECOVERY_INTERVAL_MS + 1));
    expect(listed("ses_1")).toBe(2);
    expect(listed("ses_2")).toBe(2);

    unmount();
    expect(opened).toHaveLength(1);
    expect(opened[0]?.closed).toBe(true);
  });

  it("rereads the Browsers that an event names, and both when a page moves", async () => {
    await openLists();
    change(5, "ses_1");
    await act(async () => {});
    // The list on screen has this change already.
    expect(listed("ses_1")).toBe(1);

    change(6, "ses_1");
    await waitFor(() => expect(listed("ses_1")).toBe(2));
    await act(async () => {});
    expect(listed("ses_2")).toBe(1);

    change(8, "ses_2", "ses_1");
    await waitFor(() => {
      expect(listed("ses_1")).toBe(3);
      expect(listed("ses_2")).toBe(2);
    });
  });

  it("rereads every list after a reset and after a restart of the daemon", async () => {
    await openLists();
    emit("reset");
    await waitFor(() => {
      expect(listed("ses_1")).toBe(2);
      expect(listed("ses_2")).toBe(2);
    });
    await act(async () => {});
    // The count of a new daemon starts again, so a lower number is not an older one.
    Object.assign(positions, { epoch: "two", seq: 1 });
    emit("ready", { catalog: positions });
    await waitFor(() => {
      expect(listed("ses_1")).toBe(3);
      expect(listed("ses_2")).toBe(3);
    });
  });

  it("keeps the list on screen when an older read answers after it", async () => {
    const { client, result } = await openLists();
    await waitFor(() =>
      expect(result.current.first.tabs.map(tab => tab.tab_id)).toEqual(["brw_of_ses_1"])
    );
    const late = browserTabPageFixture([], { catalog: { epoch: "one", seq: 4 } });
    vi.mocked(browserApi.list).mockResolvedValue(late);
    await act(() => client.refetchQueries({ queryKey: browserKeys.tabs(scope) }));
    expect(client.getQueryData(browserKeys.tabList(scope, "ses_1"))).toMatchObject({
      pages: [{ catalog: { epoch: "one", seq: 5 } }],
    });
    expect(result.current.first.tabs.map(tab => tab.tab_id)).toEqual(["brw_of_ses_1"]);

    vi.mocked(browserApi.list).mockResolvedValue({
      ...late,
      catalog: { epoch: "one", seq: 6 },
    });
    await act(() => client.refetchQueries({ queryKey: browserKeys.tabs(scope) }));
    await waitFor(() => expect(result.current.first.tabs).toEqual([]));
  });
});
