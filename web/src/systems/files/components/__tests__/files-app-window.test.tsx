import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Topbar, TopbarSlotProvider, UIProvider, useTopbarSlotValue } from "@compozy/ui";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { workspaceDetailOptions } from "@/systems/workspace";

import {
  filesAppPlace,
  filesAppPlaceStorageKey,
  filesAppPlaceStore,
  requestFilesAppPlace,
} from "../../hooks/use-files-app-place";
import { filesTreePrefsStore, filesTreeRootKey } from "../../hooks/use-files-tree-prefs";
import {
  directoryViewerTarget,
  fileViewerTarget,
  outsideViewerTarget,
  type FileViewerTarget,
} from "../../lib/file-viewer-target";
import { FilesExplorer } from "../files-explorer";
import { filesAppProjectStatus, filesSwitcherProjects } from "../../lib/files-app-roots";
import { FilesAppWindow } from "../files-app-window";

// The highlight worker is a Vite `?worker` bundle that jsdom cannot construct: an inert worker
// stands in at that boundary, since no test here renders highlighted text.
vi.mock("@compozy/ui/lib/code-highlight-worker", () => ({
  createCodeHighlightWorker: () =>
    ({
      postMessage: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      terminate: () => {},
    }) as unknown as Worker,
}));

// Suite: Files OS app window (file-explorer US-002; UT-047).
// Invariant: the window never strands the operator: a gone worktree offers "Switch to project
// root", and archived projects leave the switcher while an open window says so. The explorer's
// tree keeps, finds, narrows and rereads its rows as its own blocks below state.
// Owning layer: FilesAppWindow over the workspace, worktree and files adapters. Boundary: `fetch`.
const WORKSPACE = { id: "ws_1", name: "compozy", root_dir: "/r", archived_at: null };
const ARCHIVED = {
  id: "ws_old",
  name: "legacy",
  root_dir: "/o",
  archived_at: "2026-11-01T00:00:00Z",
};

function stubDaemon(options: { archivedIds?: string[] } = {}) {
  const calls: URL[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const request = input instanceof Request ? input : new Request(String(input));
      const url = new URL(request.url);
      calls.push(url);
      if (url.pathname === "/api/workspaces") {
        const archived = url.searchParams.get("archived") === "true";
        const active = [WORKSPACE].filter(w => !options.archivedIds?.includes(w.id));
        return Response.json({
          workspaces: archived
            ? [ARCHIVED, ...[WORKSPACE].filter(w => options.archivedIds?.includes(w.id))]
            : active,
        });
      }
      if (url.pathname.endsWith("/worktrees")) {
        return Response.json({ worktrees: [], discovered: [], repo: { git_backed: true } });
      }
      if (url.pathname.endsWith("/files/content")) {
        return Response.json({
          root: { kind: "workspace", workspace_id: "ws_1", name: "compozy" },
          path: url.searchParams.get("path"),
          kind: "text",
          size: 10,
          text: "# compozy\n",
          truncated: false,
        });
      }
      if (url.pathname.endsWith("/files/entries")) {
        if (url.pathname.includes("/sessions/")) {
          return Response.json({
            root: {
              kind: "worktree",
              workspace_id: "ws_1",
              worktree_id: "wt-1",
              name: "compozy",
              branch: "feat/x",
            },
            entries: [{ name: "README.md", path: "README.md", kind: "file", size: 10 }],
            truncated: false,
          });
        }
        if (url.searchParams.get("worktree_id") === "wt-gone") {
          return Response.json(
            { code: "root_unavailable", error: "this worktree is no longer on disk" },
            { status: 409 }
          );
        }
        return Response.json({
          root: { kind: "workspace", workspace_id: "ws_1", name: "compozy", branch: "main" },
          entries: [{ name: "README.md", path: "README.md", kind: "file", size: 10 }],
          truncated: false,
        });
      }
      return new Response("not found", { status: 404 });
    })
  );
  return calls;
}

function renderWindow() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <UIProvider>
        <div style={{ height: 500 }}>
          <FilesAppWindow workspaceId="ws_1" onSwitchProject={() => {}} />
        </div>
      </UIProvider>
    </QueryClientProvider>
  );
}

function treeRow(container: HTMLElement, path: string): HTMLElement | null {
  const root = container.querySelector("file-tree-container")?.shadowRoot;
  return root?.querySelector<HTMLElement>(`[data-type="item"][data-item-path="${path}"]`) ?? null;
}

const CHECKOUT = { kind: "workspace", workspaceId: "ws_1" } as const;

/** The explorer alone over the project checkout, with a daemon that answers these listings. */
function renderExplorer(target: FileViewerTarget | null = null) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onOpenFile = vi.fn();
  const view = render(
    <QueryClientProvider client={client}>
      <UIProvider>
        <div style={{ height: 500 }}>
          <FilesExplorer root={CHECKOUT} target={target} onOpenFile={onOpenFile} />
        </div>
      </UIProvider>
    </QueryClientProvider>
  );
  return { ...view, client, onOpenFile };
}

const directory = (path: string, extra = {}) => ({
  name: path.split("/").at(-1),
  path,
  kind: "directory",
  ...extra,
});
const file = (path: string, extra = {}) => ({
  name: path.split("/").at(-1),
  path,
  kind: "file",
  size: 1,
  ...extra,
});

/** Serves folder listings and name matches; returns the listing paths in request order. */
function stubListings(
  listings: Record<string, unknown[]>,
  matches: { path: string; kind: "directory" | "file" }[] = []
) {
  const listed: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const request = input instanceof Request ? input : new Request(String(input));
      const url = new URL(request.url);
      const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
      if (url.pathname.endsWith("/files/find")) {
        const results = matches.map(match => ({ ...match, score: 1, match_ranges: [] }));
        return Response.json({
          root,
          query: url.searchParams.get("q"),
          results,
          indexed_files: matches.length,
          index_truncated: false,
        });
      }
      if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
      const path = url.searchParams.get("path") ?? "";
      listed.push(path);
      return Response.json({ root, entries: listings[path] ?? [], truncated: false });
    })
  );
  return listed;
}

describe("FilesAppWindow", () => {
  beforeEach(() => {
    window.localStorage.clear();
    // The saved tree lives in memory too, so one test's folders must not open in the next.
    filesTreePrefsStore.trigger.changed({
      key: filesTreeRootKey(CHECKOUT),
      patch: { expanded: [], showIgnored: true },
    });
    filesAppPlaceStore.trigger.placed({
      workspaceId: "ws_1",
      place: { worktreeId: null, path: null },
    });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  // Operator review: the window and its tab read the open file, else the project, and the
  // project and root pickers sit in the head row instead of a row of their own.
  it("Should keep Files in the head with the pickers after it and name the tab by the open file, else the project", async () => {
    stubDaemon();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    function TabLabel() {
      return <output data-testid="tab-label">{useTopbarSlotValue()?.tabLabel}</output>;
    }
    const frame = (workspaceId: string) => (
      <QueryClientProvider client={client}>
        <UIProvider>
          <TopbarSlotProvider>
            <Topbar title="Files" />
            <TabLabel />
            <div style={{ height: 500 }}>
              <FilesAppWindow
                key={workspaceId}
                workspaceId={workspaceId}
                onSwitchProject={() => {}}
              />
            </div>
          </TopbarSlotProvider>
        </UIProvider>
      </QueryClientProvider>
    );
    const view = render(frame("ws_1"));
    const title = () => screen.getByTestId("topbar-title-text");
    const tab = () => screen.getByTestId("tab-label");
    await waitFor(() => expect(tab()).toHaveTextContent("compozy"));
    expect(title()).toHaveTextContent("Files");
    const identity = view.container.querySelector('[data-slot="topbar-identity"]');
    const context = view.container.querySelector('[data-slot="topbar-context"]');
    expect(context?.querySelector('[data-testid="files-project-switcher"]')).not.toBeNull();
    expect(context?.querySelector('[data-testid="files-root-picker"]')).not.toBeNull();
    expect(
      identity!.compareDocumentPosition(context!) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();

    act(() => requestFilesAppPlace("ws_1", { worktreeId: null, path: "docs/README.md" }));
    await waitFor(() => expect(tab()).toHaveTextContent("README.md"));
    expect(tab()).not.toHaveTextContent("docs/");
    expect(title()).toHaveTextContent("Files");

    // A root switch keeps the open file, so the tab stays on it.
    act(() =>
      filesAppPlaceStore.trigger.placed({
        workspaceId: "ws_1",
        place: { worktreeId: "wt-1", path: "docs/README.md" },
      })
    );
    await waitFor(() =>
      expect(screen.getByTestId("files-root-picker")).toHaveTextContent("Worktree unavailable")
    );
    expect(tab()).toHaveTextContent("README.md");

    // Another project: its own place, so the tab falls back to that project's name.
    view.rerender(frame("ws_old"));
    await waitFor(() => expect(tab()).toHaveTextContent("legacy"));
    expect(title()).toHaveTextContent("Files");
  });

  it("Should offer Switch to project root when the worktree is gone and reload the checkout (UT-047)", async () => {
    filesAppPlaceStore.trigger.placed({
      workspaceId: "ws_1",
      place: { worktreeId: "wt-gone", path: null },
    });
    const calls = stubDaemon();
    const { container } = renderWindow();
    fireEvent.click(await screen.findByRole("button", { name: "Switch to project root" }));
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    expect(
      calls.some(
        url => url.pathname.endsWith("/files/entries") && !url.searchParams.has("worktree_id")
      )
    ).toBe(true);
    expect(
      JSON.parse(window.localStorage.getItem(filesAppPlaceStorageKey("ws_1")) ?? "{}")
    ).toEqual({
      worktreeId: null,
      path: null,
    });
  });

  it("Should drop archived projects from the switcher and mark an archived window (UT-047)", async () => {
    expect(filesSwitcherProjects([WORKSPACE, ARCHIVED] as never).map(w => w.id)).toEqual(["ws_1"]);
    expect(
      filesAppProjectStatus("ws_old", {
        active: [WORKSPACE] as never,
        archived: [ARCHIVED] as never,
      })
    ).toBe("archived");
    stubDaemon({ archivedIds: ["ws_1"] });
    renderWindow();
    expect(await screen.findByText("Project archived")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByTestId("files-explorer")).toBeNull());
  });

  it("Should re-root an open Files window and open the requested path (US-002.AC-6)", async () => {
    const calls = stubDaemon();
    const { container } = renderWindow();
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    act(() => requestFilesAppPlace("ws_1", { worktreeId: "wt-1", path: "README.md" }));
    await waitFor(() =>
      expect(
        calls.some(
          url =>
            url.pathname.endsWith("/files/entries") &&
            url.searchParams.get("worktree_id") === "wt-1"
        )
      ).toBe(true)
    );
    await waitFor(() =>
      expect(screen.getByTestId("file-viewer-header")).toHaveTextContent("README.md")
    );

    // A transcript path outside the root arrives as written, with no project path to persist.
    act(() =>
      requestFilesAppPlace(
        "ws_1",
        { worktreeId: "wt-1", path: null },
        outsideViewerTarget("/etc/hosts")
      )
    );
    expect(await screen.findByTestId("file-viewer-outside")).toHaveTextContent("/etc/hosts");
    expect(filesAppPlace("ws_1").path).toBeNull();

    // A terminal can reveal the project root without persisting a folder as an open file.
    const priorReads = calls.filter(url => url.pathname.endsWith("/files/content")).length;
    act(() =>
      requestFilesAppPlace("ws_1", { worktreeId: null, path: null }, directoryViewerTarget(""))
    );
    await waitFor(() => expect(screen.queryByTestId("file-viewer-outside")).toBeNull());
    expect(screen.queryByTestId("file-viewer-header")).toBeNull();
    expect(filesAppPlace("ws_1")).toEqual({ worktreeId: null, path: null });
    fireEvent.change(screen.getByTestId("files-filter"), { target: { value: "unrelated" } });
    fireEvent.click(screen.getByTestId("files-pane-search"));
    expect(screen.getByTestId("files-pane-search")).toHaveAttribute("aria-pressed", "true");
    act(() =>
      requestFilesAppPlace("ws_1", { worktreeId: null, path: null }, directoryViewerTarget(""))
    );
    expect(screen.getByTestId("files-pane-files")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("files-filter")).toHaveValue("");
    expect(calls.filter(url => url.pathname.endsWith("/files/content"))).toHaveLength(priorReads);
  });

  // US-001: a folder whose listing fails says so with Retry, instead of looking empty, and
  // asks again on Retry or on the next expansion (`retry: false` never would).
  it("Should show a failed folder with Retry and list it once the retry succeeds", async () => {
    let srcFails = true;
    const srcCalls: number[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        if (url.searchParams.get("path") === "src") {
          srcCalls.push(srcCalls.length);
          return srcFails
            ? Response.json({ code: "internal", error: "listing failed" }, { status: 500 })
            : Response.json({
                root,
                entries: [{ name: "main.go", path: "src/main.go", kind: "file", size: 1 }],
                truncated: false,
              });
        }
        return Response.json({
          root,
          entries: [{ name: "src", path: "src", kind: "directory" }],
          truncated: false,
        });
      })
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <div style={{ height: 500 }}>
            <FilesExplorer
              root={{ kind: "workspace", workspaceId: "ws_1" }}
              target={null}
              onOpenFile={() => {}}
            />
          </div>
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => expect(treeRow(container, "src/")).not.toBeNull());

    act(() => treeRow(container, "src/")!.click());
    expect(await screen.findByTestId("files-tree-folder-error")).toHaveTextContent(
      "src: Couldn't load this folder"
    );
    expect(srcCalls).toHaveLength(1);

    // Collapsing and re-expanding asks again.
    act(() => treeRow(container, "src/")!.click());
    act(() => treeRow(container, "src/")!.click());
    await waitFor(() => expect(srcCalls).toHaveLength(2));
    expect(await screen.findByTestId("files-tree-folder-error")).toBeInTheDocument();

    srcFails = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(treeRow(container, "src/main.go")).not.toBeNull());
    expect(screen.queryByTestId("files-tree-folder-error")).toBeNull();
    expect(srcCalls).toHaveLength(3);
  });

  // Perf audit P-5 and the status-snapshot contract. Invariant: Refresh refetches only the
  // folders on screen, each with `Cache-Control: no-cache`; a collapsed folder issues no request
  // (it is only marked stale), and a plain expansion never bypasses the snapshot.
  it("Should refresh only shown folders, fresh, and leave collapsed ones idle", async () => {
    const requests: { path: string; fresh: boolean }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
        const path = url.searchParams.get("path") ?? "";
        requests.push({ path, fresh: request.headers.get("cache-control") === "no-cache" });
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        const entries =
          path === ""
            ? [
                { name: "docs", path: "docs", kind: "directory" },
                { name: "src", path: "src", kind: "directory" },
              ]
            : [{ name: "a.txt", path: `${path}/a.txt`, kind: "file", size: 1 }];
        return Response.json({ root, entries, truncated: false });
      })
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <div style={{ height: 500 }}>
            <FilesExplorer
              root={{ kind: "workspace", workspaceId: "ws_1" }}
              target={null}
              onOpenFile={() => {}}
            />
          </div>
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => expect(treeRow(container, "src/")).not.toBeNull());

    // docs stays open; src is expanded, loaded, then collapsed.
    act(() => treeRow(container, "docs/")!.click());
    act(() => treeRow(container, "src/")!.click());
    await waitFor(() => expect(treeRow(container, "src/a.txt")).not.toBeNull());
    await waitFor(() => expect(treeRow(container, "docs/a.txt")).not.toBeNull());
    act(() => treeRow(container, "src/")!.click());
    expect(requests).toEqual([
      { path: "", fresh: false },
      { path: "docs", fresh: false },
      { path: "src", fresh: false },
    ]);

    requests.length = 0;
    fireEvent.click(screen.getByTestId("files-view-menu"));
    fireEvent.click(await screen.findByTestId("files-refresh"));
    await waitFor(() => expect(requests).toHaveLength(2));
    expect(requests).toEqual(
      expect.arrayContaining([
        { path: "", fresh: true },
        { path: "docs", fresh: true },
      ])
    );

    // Re-expanding the collapsed folder reads it again (it was marked stale), from the snapshot.
    act(() => treeRow(container, "src/")!.click());
    await waitFor(() => expect(requests).toHaveLength(3));
    expect(requests[2]).toEqual({ path: "src", fresh: false });
  });

  // Greptile follow-up on revealKey. Invariant: choosing a folder in Go to file reveals it every
  // time, even when it is the same folder and the user collapsed it since.
  it("Should reveal the same Go to file folder again after the user collapsed it", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        if (url.pathname.endsWith("/files/find")) {
          return Response.json({
            root,
            query: url.searchParams.get("q"),
            results: [{ path: "web/src", kind: "directory", score: 10, match_ranges: [[4, 7]] }],
            indexed_files: 3,
            index_truncated: false,
          });
        }
        if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
        const path = url.searchParams.get("path") ?? "";
        const entries: Record<string, unknown[]> = {
          "": [{ name: "web", path: "web", kind: "directory" }],
          // A sibling file keeps `web/` its own row; a lone `src` would join it as `web / src`.
          web: [
            { name: "src", path: "web/src", kind: "directory" },
            { name: "package.json", path: "web/package.json", kind: "file", size: 1 },
          ],
          "web/src": [{ name: "main.tsx", path: "web/src/main.tsx", kind: "file", size: 1 }],
        };
        return Response.json({ root, entries: entries[path] ?? [], truncated: false });
      })
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <div style={{ height: 500 }}>
            <FilesExplorer
              root={{ kind: "workspace", workspaceId: "ws_1" }}
              target={null}
              onOpenFile={() => {}}
            />
          </div>
        </UIProvider>
      </QueryClientProvider>
    );
    const chooseFolder = async () => {
      fireEvent.click(screen.getByTestId("files-go-to-file"));
      fireEvent.change(await screen.findByTestId("go-to-file-input"), {
        target: { value: "src" },
      });
      const rows = await screen.findAllByTestId("go-to-file-row", {}, { timeout: 3000 });
      fireEvent.click(rows.find(row => row.dataset.path === "web/src")!);
      await waitFor(() => expect(screen.queryByTestId("go-to-file")).toBeNull());
    };
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());

    await chooseFolder();
    await waitFor(() => expect(treeRow(container, "web/src/main.tsx")).not.toBeNull());
    expect(treeRow(container, "web/")).toHaveAttribute("aria-expanded", "true");

    act(() => treeRow(container, "web/")!.click());
    await waitFor(() =>
      expect(treeRow(container, "web/")).toHaveAttribute("aria-expanded", "false")
    );

    await chooseFolder();
    await waitFor(() =>
      expect(treeRow(container, "web/")).toHaveAttribute("aria-expanded", "true")
    );
    await waitFor(() =>
      expect(treeRow(container, "web/src/")).toHaveAttribute("aria-selected", "true")
    );
    expect(treeRow(container, "web/src/main.tsx")).not.toBeNull();
  });

  it("Should reveal the same Go to file folder through a flattened lazy chain again", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        if (url.pathname.endsWith("/files/find")) {
          return Response.json({
            root,
            query: url.searchParams.get("q"),
            results: [{ path: "web/src", kind: "directory", score: 10, match_ranges: [[4, 7]] }],
            indexed_files: 3,
            index_truncated: false,
          });
        }
        if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
        const path = url.searchParams.get("path") ?? "";
        const entries: Record<string, unknown[]> = {
          "": [{ name: "web", path: "web", kind: "directory" }],
          web: [{ name: "src", path: "web/src", kind: "directory" }],
          "web/src": [{ name: "main.tsx", path: "web/src/main.tsx", kind: "file", size: 1 }],
        };
        return Response.json({ root, entries: entries[path] ?? [], truncated: false });
      })
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <div style={{ height: 500 }}>
            <FilesExplorer
              root={{ kind: "workspace", workspaceId: "ws_1" }}
              target={null}
              onOpenFile={() => {}}
            />
          </div>
        </UIProvider>
      </QueryClientProvider>
    );
    const chooseFolder = async () => {
      fireEvent.click(screen.getByTestId("files-go-to-file"));
      fireEvent.change(await screen.findByTestId("go-to-file-input"), {
        target: { value: "src" },
      });
      const rows = await screen.findAllByTestId("go-to-file-row", {}, { timeout: 3000 });
      fireEvent.click(rows.find(row => row.dataset.path === "web/src")!);
      await waitFor(() => expect(screen.queryByTestId("go-to-file")).toBeNull());
    };
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());

    await chooseFolder();
    await waitFor(() => expect(treeRow(container, "web/src/main.tsx")).not.toBeNull());
    expect(treeRow(container, "web/src/")).toHaveAttribute("aria-expanded", "true");
    expect(treeRow(container, "web/src/")).toHaveAttribute("aria-selected", "true");
    expect(treeRow(container, "web/")).toBeNull();

    act(() => treeRow(container, "web/src/")!.click());
    await waitFor(() =>
      expect(treeRow(container, "web/src/")).toHaveAttribute("aria-expanded", "false")
    );

    await waitFor(() => expect(treeRow(container, "web/src/main.tsx")).toBeNull());

    await chooseFolder();
    await waitFor(() =>
      expect(treeRow(container, "web/src/")).toHaveAttribute("aria-expanded", "true")
    );
    await waitFor(() =>
      expect(treeRow(container, "web/src/")).toHaveAttribute("aria-selected", "true")
    );
    expect(treeRow(container, "web/src/main.tsx")).not.toBeNull();
  });

  // Files app UX D4. Invariant: the tree comes back as it was left — its open folders and Show
  // ignored, for each root — and Collapse all forgets the open ones, listed or not.
  it("Should restore the expanded folders of a root and forget them on Collapse all", async () => {
    const listings = {
      "": [directory("web"), file("README.md")],
      web: [directory("web/src"), file("web/package.json")],
      "web/src": [file("web/src/main.tsx")],
    };
    stubListings(listings);
    const first = renderExplorer();
    await waitFor(() => expect(treeRow(first.container, "web/")).not.toBeNull());
    act(() => treeRow(first.container, "web/")!.click());
    await waitFor(() => expect(treeRow(first.container, "web/src/")).not.toBeNull());
    act(() => treeRow(first.container, "web/src/")!.click());
    await waitFor(() => expect(treeRow(first.container, "web/src/main.tsx")).not.toBeNull());
    first.unmount();

    const listed = stubListings(listings);
    const second = renderExplorer();
    await waitFor(() => expect(treeRow(second.container, "web/src/main.tsx")).not.toBeNull());
    expect([...listed].sort()).toEqual(["", "web", "web/src"]);

    fireEvent.click(screen.getByTestId("files-collapse-all"));
    await waitFor(() => expect(treeRow(second.container, "web/src/")).toBeNull());
    expect(screen.getByTestId("files-collapse-all")).toBeDisabled();
    second.unmount();

    const third = renderExplorer();
    await waitFor(() => expect(treeRow(third.container, "web/")).not.toBeNull());
    expect(treeRow(third.container, "web/")).toHaveAttribute("aria-expanded", "false");
  });

  // Invariant: the filter answers for the whole root, not only for the folders the tree listed,
  // and it never becomes the saved expansion.
  it("Should find a name in a folder that is not listed and keep the saved folders", async () => {
    stubListings({ "": [directory("web"), file("README.md")] }, [
      { path: "web/src/main.tsx", kind: "file" },
    ]);
    const { container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());
    fireEvent.change(screen.getByTestId("files-filter"), { target: { value: "main" } });
    expect(await screen.findByText("Searching other folders…")).toBeInTheDocument();
    await waitFor(() => expect(treeRow(container, "web/src/main.tsx")).not.toBeNull());
    expect(treeRow(container, "README.md")).toBeNull();
    fireEvent.change(screen.getByTestId("files-filter"), { target: { value: "" } });
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    expect(
      filesTreePrefsStore.getSnapshot().context.byRoot[filesTreeRootKey(CHECKOUT)]?.expanded
    ).toEqual([]);
  });

  // Invariant: Changed only shows each change and the way to it, and the "…" says that the tree
  // hides files.
  it("Should show only changed files and say that a view option hides the rest", async () => {
    stubListings({
      "": [
        directory("docs"),
        directory("web", { contains_changes: true }),
        file("go.mod", { git_status: "modified" }),
        file("README.md"),
      ],
    });
    const { container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    const menu = screen.getByRole("button", { name: "View options" });
    expect(menu).not.toHaveAttribute("aria-description");
    fireEvent.click(menu);
    fireEvent.click(await screen.findByRole("menuitemcheckbox", { name: "Show changed only" }));
    await waitFor(() => expect(treeRow(container, "README.md")).toBeNull());
    expect(treeRow(container, "docs/")).toBeNull();
    expect(treeRow(container, "go.mod")).not.toBeNull();
    expect(treeRow(container, "web/")).not.toBeNull();
    expect(menu).toHaveAttribute("aria-description", "File filters active");
  });

  // Invariant: the tree and its status follow the disk without a poll: coming back to the window
  // reads the folders on screen again, and a burst of focus events is one read.
  it("Should read the shown folders again when the browser window gets focus", async () => {
    const listed = stubListings({ "": [file("README.md")] });
    const { container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    expect(listed).toEqual([""]);
    fireEvent.focus(window);
    fireEvent.focus(window);
    await waitFor(() => expect(listed).toEqual(["", ""]));
  });

  // Invariant: the same refresh confirms the URL of an open HTML page, and the page keeps its frame
  // while the URL and the file are unchanged.
  it("Should confirm an open HTML page when the browser window gets focus, without a reload", async () => {
    let grants = 0;
    let reads = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(input instanceof Request ? input.url : String(input));
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        if (url.pathname.endsWith("/files/previews")) {
          grants += 1;
          return Response.json({
            preview: {
              url: "/api/file-previews/one/page.html",
              expires_at: new Date(Date.now() + 3_600_000).toISOString(),
            },
          });
        }
        if (url.pathname.endsWith("/files/content")) {
          reads += 1;
          return Response.json({
            root,
            path: "page.html",
            kind: "text",
            size: 13,
            text: "<h1>Page</h1>",
            revision: "r1",
            truncated: false,
          });
        }
        if (url.pathname.endsWith("/files/entries")) {
          return Response.json({ root, entries: [file("page.html")], truncated: false });
        }
        return new Response("{}", { status: 404 });
      })
    );
    renderExplorer(fileViewerTarget("page.html"));
    const live = await screen.findByTestId("file-html-live");
    const frame = live.querySelector("iframe");
    expect(grants).toBe(1);
    fireEvent.focus(window);
    await waitFor(() => expect([reads, grants]).toEqual([2, 2]));
    expect([...live.querySelectorAll("iframe")]).toEqual([frame]);
  });

  // Invariant: the copy shortcuts name the row that has focus, else the open file.
  it("Should copy the focused row's path, else the open file's, from the keyboard", async () => {
    const clipboard = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    try {
      stubListings({ "": [directory("web"), file("README.md")] });
      const { container, client } = renderExplorer(fileViewerTarget("docs/guide.md"));
      client.setQueryData(workspaceDetailOptions("ws_1").queryKey, {
        workspace: { ...WORKSPACE, add_dirs: [], created_at: "", updated_at: "" },
      } as never);
      await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());
      const chord = { key: "ç", code: "KeyC", metaKey: true, altKey: true };
      fireEvent.keyDown(treeRow(container, "web/")!, {
        ...chord,
        shiftKey: true,
        composed: true,
      });
      expect(writeText).toHaveBeenLastCalledWith("web");
      fireEvent.keyDown(screen.getByTestId("files-filter"), chord);
      await waitFor(() => expect(writeText).toHaveBeenLastCalledWith("/r/docs/guide.md"));
    } finally {
      if (clipboard) Object.defineProperty(navigator, "clipboard", clipboard);
      else Reflect.deleteProperty(navigator, "clipboard");
    }
  });

  // US-012: remote FilesAppWindow routes workspace, worktree, and files reads through `/c/{id}`
  // and renders plain-English copy when `files:read` is denied.
  it("Should route remote Files reads through /c/{id} and render remote_scope_denied copy", async () => {
    const COMPUTER_ID = "cmp_7f3k2q9x";
    const remoteCalls: string[] = [];
    let denyFiles = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        remoteCalls.push(url.pathname);
        if (url.pathname === "/api/computers") {
          return Response.json({ computers: [], local: { run_agents: true } });
        }
        if (url.pathname === `/c/${COMPUTER_ID}/api/workspaces`) {
          const archived = url.searchParams.get("archived") === "true";
          return Response.json({
            workspaces: archived
              ? []
              : [
                  {
                    id: "ws_remote",
                    name: "remote-repo",
                    root_dir: "/srv/repo",
                    archived_at: null,
                  },
                ],
          });
        }
        if (url.pathname === `/c/${COMPUTER_ID}/api/workspaces/ws_remote/worktrees`) {
          return Response.json({ worktrees: [], discovered: [], repo: { git_backed: true } });
        }
        if (url.pathname === `/c/${COMPUTER_ID}/api/workspaces/ws_remote/files/entries`) {
          if (denyFiles) {
            return Response.json(
              {
                code: "remote_scope_denied",
                error: "scope files:read is required",
                details: { scope: "files:read" },
              },
              { status: 403 }
            );
          }
          return Response.json({
            root: { kind: "workspace", workspace_id: "ws_remote", name: "remote-repo" },
            entries: [
              { name: "remote-notes.txt", path: "remote-notes.txt", kind: "file", size: 12 },
            ],
            truncated: false,
          });
        }
        return new Response("not found", { status: 404 });
      })
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <ComputerScopeContext value={COMPUTER_ID}>
            <div style={{ height: 500 }}>
              <FilesAppWindow workspaceId="ws_remote" onSwitchProject={() => {}} />
            </div>
          </ComputerScopeContext>
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => expect(treeRow(view.container, "remote-notes.txt")).not.toBeNull());
    expect(remoteCalls).toContain(`/c/${COMPUTER_ID}/api/workspaces/ws_remote/files/entries`);
    expect(remoteCalls).not.toContain("/api/workspaces/ws_remote/files/entries");

    denyFiles = true;
    view.unmount();
    const deniedClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={deniedClient}>
        <UIProvider>
          <ComputerScopeContext value={COMPUTER_ID}>
            <div style={{ height: 500 }}>
              <FilesAppWindow workspaceId="ws_remote" onSwitchProject={() => {}} />
            </div>
          </ComputerScopeContext>
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByTestId("files-tree-error")).toHaveTextContent(
      "Reading files isn't allowed from this device"
    );
  });
});
